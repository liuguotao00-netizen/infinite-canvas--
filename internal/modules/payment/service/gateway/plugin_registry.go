package payment

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

// BuildPluginRegistry 由 pluginruntime 注入调用：读取已启用支付插件快照，
// 校验包完整性、物料化 RPC 后端并构造 Provider 注册表。
// 返回 invalid/digest 让 pluginruntime 统一更新插件状态，避免插件运行时反向依赖支付实现。
func BuildPluginRegistry(packageDir string, plugins []pluginruntime.PaymentPluginSpec) (pluginruntime.PaymentBuildResult, error) {
	result := pluginruntime.PaymentBuildResult{
		Invalid: map[string]string{},
		Digests: map[string]string{},
	}
	providers := make([]Provider, 0)
	// 所有支付插件共享单一有界信号量，防止多渠道/多版本并发叠加打满进程与 FD。
	sharedSem := make(chan struct{}, defaultRPCConcurrency)
	seen := map[string]string{}
	invalid := func(id, message string) {
		result.Invalid[id] = message
	}
	collectProviderIDs := func(manifest protocol.Manifest) ([]string, string) {
		providerIDs := make([]string, 0, len(manifest.Contributes.PaymentProviders))
		local := map[string]struct{}{}
		for _, contribution := range manifest.Contributes.PaymentProviders {
			providerID := strings.TrimSpace(contribution.ID)
			if providerID == "" {
				return nil, "支付插件缺少 provider id"
			}
			if _, dup := local[providerID]; dup {
				return nil, fmt.Sprintf("支付插件包含重复的支付 Provider %s", providerID)
			}
			if owner, dup := seen[providerID]; dup {
				return nil, fmt.Sprintf("支付 Provider %s 与插件 %s 冲突", providerID, owner)
			}
			local[providerID] = struct{}{}
			providerIDs = append(providerIDs, providerID)
		}
		return providerIDs, ""
	}
	commitPlugin := func(pluginID string, manifest protocol.Manifest, providerIDs []string, build func(contribution protocol.ManifestPaymentProvider) (Provider, error)) bool {
		localProviders := make([]Provider, 0, len(manifest.Contributes.PaymentProviders))
		for _, contribution := range manifest.Contributes.PaymentProviders {
			provider, err := build(contribution)
			if err != nil {
				invalid(pluginID, err.Error())
				return false
			}
			localProviders = append(localProviders, provider)
		}
		if result.Invalid[pluginID] != "" {
			return false
		}
		for _, providerID := range providerIDs {
			seen[providerID] = pluginID
		}
		providers = append(providers, localProviders...)
		return true
	}
	for _, item := range plugins {
		if !item.Enabled {
			continue
		}
		manifest := item.Manifest
		if len(manifest.Contributes.PaymentProviders) == 0 {
			continue
		}
		backend := strings.TrimSpace(manifest.Runtime.Backend)
		if backend != "" && !strings.EqualFold(backend, "rpc") {
			invalid(item.ID, "支付插件仅支持 rpc 运行时")
			continue
		}
		backendEntry := strings.TrimSpace(manifest.Runtime.BackendEntry)
		if backendEntry == "" {
			backendEntry = "backend/provider"
		}
		packageData, pkgErr := readCachedPaymentPackage(packageDir, item)
		if pkgErr == nil {
			digest := strings.TrimSpace(item.PackageSHA256)
			if digest == "" {
				digest = pluginHash(packageData)
				result.Digests[item.ID] = digest
			}
			if !strings.EqualFold(pluginHash(packageData), digest) {
				invalid(item.ID, "支付插件包完整性校验失败")
				continue
			}
			runtimeDir, materializeErr := materializePaymentBackendFromPackage(packageDir, digest, backendEntry, packageData)
			if materializeErr != nil {
				invalid(item.ID, materializeErr.Error())
				continue
			}
			providerIDs, problem := collectProviderIDs(manifest)
			if problem != "" {
				invalid(item.ID, problem)
				continue
			}
			commitPlugin(item.ID, manifest, providerIDs, func(contribution protocol.ManifestPaymentProvider) (Provider, error) {
				p, err := NewRPCProvider(DescriptorFromManifest(manifest, contribution), runtimeDir, backendEntry)
				if err == nil {
					p.SetConcurrencyLimiter(sharedSem)
				}
				return p, err
			})
			continue
		}
		if !errors.Is(pkgErr, os.ErrNotExist) {
			invalid(item.ID, pkgErr.Error())
			continue
		}
		commandHint := strings.TrimSpace(manifest.Runtime.CommandHint)
		if commandHint == "" {
			commandHint = commandHintFromManifest(manifest)
		}
		if commandHint == "" {
			invalid(item.ID, "支付插件缺少 runtime.commandHint 或可安装的 .yingce-plugin 包")
			continue
		}
		command, err := ResolvePluginCommand(commandHint)
		if err != nil {
			invalid(item.ID, err.Error())
			continue
		}
		providerIDs, problem := collectProviderIDs(manifest)
		if problem != "" {
			invalid(item.ID, problem)
			continue
		}
		commitPlugin(item.ID, manifest, providerIDs, func(contribution protocol.ManifestPaymentProvider) (Provider, error) {
			p, err := NewExecRPCProvider(DescriptorFromManifest(manifest, contribution), command)
			if err == nil {
				p.SetConcurrencyLimiter(sharedSem)
			}
			return p, err
		})
	}
	var registry *Registry
	var err error
	if len(providers) == 0 {
		registry, err = NewRegistry()
	} else {
		registry, err = NewRegistry(providers...)
	}
	if err != nil {
		return result, err
	}
	result.Registry = registry
	return result, nil
}

func commandHintFromManifest(manifest protocol.Manifest) string {
	raw, err := json.Marshal(manifest)
	if err != nil {
		return ""
	}
	var wire struct {
		Runtime struct {
			CommandHint string `json:"commandHint"`
		} `json:"runtime"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return ""
	}
	return strings.TrimSpace(wire.Runtime.CommandHint)
}

func pluginHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

const paymentRuntimeReadyFile = ".ready"

// materializePaymentBackendFromPackage 解包并落盘支付插件 RPC 运行目录。
// 目录以包摘要命名，先写临时目录再原子 rename；已就绪目录直接复用。
func materializePaymentBackendFromPackage(packageDir, hash, backendEntry string, packageData []byte) (string, error) {
	digest := strings.ToLower(strings.TrimSpace(hash))
	root := filepath.Join(packageDir, "runtime", digest)
	entry := strings.TrimSpace(backendEntry)
	if len(digest) == sha256.Size*2 && paymentRuntimeReady(root, digest, entry) {
		return root, nil
	}
	hostCandidates := make(map[string]struct{})
	for _, candidate := range protocol.PaymentRPCBackendCandidates(entry, runtime.GOOS, runtime.GOARCH) {
		hostCandidates[candidate] = struct{}{}
	}
	pkg, err := protocol.ParsePluginPackageFiles(packageData, func(name string) bool {
		if !strings.HasPrefix(name, "backend/") {
			return false
		}
		if _, host := hostCandidates[name]; host {
			return true
		}
		return !protocol.IsPaymentRPCBackendArtifact(entry, name)
	})
	if err != nil {
		return "", err
	}
	return materializePaymentBackend(packageDir, hash, pkg)
}

func materializePaymentBackend(packageDir, hash string, pkg protocol.PluginPackage) (string, error) {
	digest := strings.ToLower(strings.TrimSpace(hash))
	if len(digest) != sha256.Size*2 {
		return "", errors.New("支付插件包摘要无效")
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", errors.New("支付插件包摘要无效")
	}
	runtimeRoot := filepath.Join(packageDir, "runtime")
	root := filepath.Join(runtimeRoot, digest)
	backendEntry := strings.TrimSpace(pkg.Manifest.Runtime.BackendEntry)
	if paymentRuntimeReady(root, digest, backendEntry) {
		return root, nil
	}
	if err := os.MkdirAll(runtimeRoot, 0o700); err != nil {
		return "", fmt.Errorf("创建支付插件运行目录失败：%w", err)
	}
	temporaryRoot, err := os.MkdirTemp(runtimeRoot, ".payment-runtime-")
	if err != nil {
		return "", fmt.Errorf("创建支付插件临时运行目录失败：%w", err)
	}
	defer os.RemoveAll(temporaryRoot)
	for name, content := range pkg.Files {
		if content == nil || !strings.HasPrefix(name, "backend/") || strings.HasSuffix(name, "/") {
			continue
		}
		target := filepath.Join(temporaryRoot, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(target, content, 0o700); err != nil {
			return "", fmt.Errorf("写入支付插件运行文件失败：%w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(temporaryRoot, paymentRuntimeReadyFile), []byte(digest+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("写入支付插件运行状态失败：%w", err)
	}
	if err := os.Rename(temporaryRoot, root); err != nil {
		if paymentRuntimeReady(root, digest, backendEntry) {
			return root, nil
		}
		if removeErr := os.RemoveAll(root); removeErr != nil {
			return "", fmt.Errorf("清理未完成的支付插件运行目录失败：%w", removeErr)
		}
		if renameErr := os.Rename(temporaryRoot, root); renameErr != nil {
			return "", fmt.Errorf("发布支付插件运行目录失败：%w", renameErr)
		}
	}
	return root, nil
}

func paymentRuntimeReady(root, digest, backendEntry string) bool {
	ready, err := os.ReadFile(filepath.Join(root, paymentRuntimeReadyFile))
	if err != nil || strings.TrimSpace(string(ready)) != digest {
		return false
	}
	return protocol.HasAnyPaymentRPCBackend(backendEntry, paymentRuntimeBackendFiles(root))
}

func paymentRuntimeBackendFiles(root string) map[string][]byte {
	files := map[string][]byte{}
	backendRoot := filepath.Join(root, "backend")
	_ = filepath.WalkDir(backendRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		files[filepath.ToSlash(rel)] = []byte{1}
		return nil
	})
	return files
}

func readCachedPaymentPackage(packageDir string, item pluginruntime.PaymentPluginSpec) ([]byte, error) {
	name := strings.TrimSpace(item.PackagePath)
	if name == "" {
		name = strings.TrimSpace(item.PackageSHA256) + ".yingce-plugin"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".yingce-plugin") {
		if digest := strings.TrimSpace(item.PackageSHA256); digest != "" {
			name = digest + ".yingce-plugin"
		} else {
			return nil, os.ErrNotExist
		}
	}
	full := filepath.Join(packageDir, filepath.Base(name))
	return os.ReadFile(full)
}
