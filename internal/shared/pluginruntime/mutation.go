package pluginruntime

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func (c *Center) Snapshot() []record {
	c.mu.RLock()
	defer c.mu.RUnlock()
	items := make([]record, 0, len(c.plugins))
	for _, item := range c.plugins {
		items = append(items, item)
	}
	return items
}

func (c *Center) Install(data []byte, fileName string, checks ...func(protocol.Manifest) error) (InstallResult, error) {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	return c.installLocked(data, fileName, checks...)
}

func (c *Center) SetEnabled(id string, enabled bool) (PluginView, error) {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	c.mu.RLock()
	rec, ok := c.plugins[strings.TrimSpace(id)]
	c.mu.RUnlock()
	if !ok {
		return PluginView{}, fmt.Errorf("插件 %q 不存在", id)
	}
	var manifest protocol.Manifest
	if err := json.Unmarshal(rec.Raw, &manifest); err != nil {
		return PluginView{}, err
	}
	manifest.Metadata.Enabled = enabled
	raw, err := json.Marshal(manifest)
	if err != nil {
		return PluginView{}, err
	}
	stored, err := c.readRegistry()
	if err != nil {
		return PluginView{}, err
	}
	for index := range stored {
		if stored[index].ID == rec.Metadata.ID {
			stored[index].Raw = raw
			stored[index].UpdatedAt = time.Now().UTC()
		}
	}
	if err := c.writeRegistry(stored); err != nil {
		return PluginView{}, err
	}
	if err := c.reloadLocked(); err != nil {
		return PluginView{}, err
	}
	for _, item := range c.List() {
		if item.Manifest.ID == manifest.Metadata.ID {
			return item, nil
		}
	}
	return PluginView{}, errors.New("插件状态更新后未加载")
}

func (c *Center) Uninstall(id string) error {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	c.mu.RLock()
	rec, ok := c.plugins[strings.TrimSpace(id)]
	c.mu.RUnlock()
	if !ok {
		return fmt.Errorf("插件 %q 不存在", id)
	}
	if isBuiltInSource(rec.Source) {
		return fmt.Errorf("内置插件 %q 不能卸载，可停用该插件", id)
	}
	stored, err := c.readRegistry()
	if err != nil {
		return err
	}
	filtered := stored[:0]
	retained := false
	for _, item := range stored {
		if item.ID == rec.Metadata.ID {
			var manifest protocol.Manifest
			if err := json.Unmarshal(item.Raw, &manifest); err != nil {
				return err
			}
			if len(manifest.Contributes.Providers) > 0 && item.PackagePath != "" {
				item.Withdrawn, retained = true, true
				filtered = append(filtered, item)
			}
		} else {
			filtered = append(filtered, item)
		}
	}
	if err := c.writeRegistry(filtered); err != nil {
		return err
	}
	if err := c.reloadLocked(); err != nil {
		return err
	}
	if !retained && rec.PackagePath != "" {
		_ = os.Remove(filepath.Join(c.packageDir, filepath.Base(rec.PackagePath)))
	}
	return nil
}

func (c *Center) PackageBytes(id string) ([]byte, string, error) {
	c.mu.RLock()
	rec, ok := c.plugins[strings.TrimSpace(id)]
	c.mu.RUnlock()
	if !ok {
		return nil, "", fmt.Errorf("插件 %q 不存在", id)
	}
	if rec.PackagePath == "" {
		return nil, "", fmt.Errorf("插件 %q 没有可下载的包文件", id)
	}
	cachePath := filepath.Join(c.packageDir, filepath.Base(rec.PackagePath))
	if data, err := os.ReadFile(cachePath); err == nil {
		return data, rec.FileName, nil
	}
	manifestPath := filepath.Join(rec.PackagePath, manifestFileName)
	if _, err := os.Stat(manifestPath); err != nil {
		return nil, "", fmt.Errorf("读取插件包失败：%w", err)
	}
	return packManifestDir(rec.PackagePath)
}

func (c *Center) VerifiedRequestManifest(id string, release PackageVersion, enabled bool) (*protocol.Manifest, error) {
	if _, err := parseSHA256(release.SHA256); err != nil {
		return nil, fmt.Errorf("请求插件 %s@%s 包摘要无效", id, release.Version)
	}
	data, err := os.ReadFile(filepath.Join(c.packageDir, release.SHA256+".yingce-plugin"))
	if err != nil {
		return nil, fmt.Errorf("读取请求插件 %s@%s：%w", id, release.Version, err)
	}
	if pluginHash(data) != release.SHA256 {
		return nil, fmt.Errorf("请求插件 %s@%s 包摘要校验失败", id, release.Version)
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return nil, err
	}
	if pkg.Manifest.Metadata.ID != id || pkg.Manifest.Metadata.Version != release.Version {
		return nil, fmt.Errorf("请求插件 %s@%s 与原包清单不符", id, release.Version)
	}
	pkg.Manifest.Metadata.Enabled = enabled
	return &pkg.Manifest, nil
}

func (c *Center) installLocked(data []byte, fileName string, checks ...func(protocol.Manifest) error) (InstallResult, error) {
	if len(data) == 0 {
		return InstallResult{}, kernel.BadRequest("上传的插件包为空，请选择完整的 .yingce-plugin 文件。")
	}
	if len(data) > protocol.PluginPackageMaxBytes {
		return InstallResult{}, kernel.BadRequest("上传的插件包超过大小限制。")
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) {
			return InstallResult{}, kernel.WrapAppError(kernel.CodeInvalidArgument, "无法读取插件 ZIP 包，请重新选择完整的 .yingce-plugin 文件。", err)
		}
		return InstallResult{}, kernel.WrapAppError(kernel.CodeInvalidArgument, "插件包校验失败，请检查根目录的 manifest.json 和所需文件。", err)
	}
	manifest := pkg.Manifest
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	if strings.HasPrefix(backend, "host:") {
		return InstallResult{}, kernel.BadRequest("上传插件不能使用宿主内置执行器")
	}
	if len(manifest.Contributes.PaymentProviders) > 0 && backend != "" && !strings.EqualFold(backend, "rpc") {
		return InstallResult{}, kernel.BadRequest("支付插件仅支持 rpc 运行时")
	}
	if len(manifest.Contributes.PaymentProviders) == 0 {
		if _, err := protocol.LoadInstalledProviders(pkg.ManifestRaw); err != nil {
			return InstallResult{}, kernel.WrapAppError(kernel.CodeInvalidArgument, "插件声明的请求协议无法加载，请检查 manifest.json 与后端版本。", err)
		}
	}
	c.mu.RLock()
	existing, exists := c.plugins[manifest.Metadata.ID]
	c.mu.RUnlock()
	hash := pluginHash(data)
	if exists && len(manifest.Contributes.Providers) != 0 && existing.Metadata.Version == manifest.Metadata.Version {
		if existing.PackageSHA256 != hash {
			return InstallResult{}, kernel.NewAppError(kernel.CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
		}
		return InstallResult{Plugin: existing.view()}, nil
	}
	if exists {
		if err := checkBuiltInReplacement(existing.Source, existing.Raw, manifest); err != nil {
			return InstallResult{}, err
		}
	}
	for _, check := range checks {
		if err := check(manifest); err != nil {
			return InstallResult{}, err
		}
	}
	manifest.Metadata.Enabled = exists && existing.Metadata.Enabled
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		return InstallResult{}, err
	}
	packageName := filepath.Base(strings.TrimSpace(fileName))
	if packageName == "." || packageName == "" {
		packageName = manifest.Metadata.ID + ".yingce-plugin"
	}
	packagePath := filepath.Join(c.packageDir, hash+".yingce-plugin")
	stored, err := c.readRegistry()
	if err != nil {
		return InstallResult{}, err
	}
	previousStored := append([]registryRecord(nil), stored...)
	now := time.Now().UTC()
	newRecord := registryRecord{
		ID: manifest.Metadata.ID, Raw: manifestData, Source: OriginUploaded, FileName: packageName,
		PackagePath: filepath.Base(packagePath), PackageSHA256: hash, InstalledAt: now, UpdatedAt: now,
	}
	replaced := false
	for index, old := range stored {
		if old.ID != newRecord.ID {
			continue
		}
		if err := checkBuiltInReplacement(old.Source, old.Raw, manifest); err != nil {
			return InstallResult{}, err
		}
		if !old.Withdrawn && exists {
			for _, release := range existing.History {
				if release.Version == manifest.Metadata.Version && release.SHA256 == hash {
					return InstallResult{Plugin: existing.view()}, nil
				}
			}
		}
		newRecord.History, err = retainRequestPackage(old, manifest, hash)
		if err != nil {
			return InstallResult{}, err
		}
		newRecord.InstalledAt = old.InstalledAt
		stored[index], replaced = newRecord, true
		break
	}
	if !replaced {
		stored = append(stored, newRecord)
	}
	if err := writePluginFile(packagePath, data); err != nil {
		return InstallResult{}, fmt.Errorf("保存插件包失败：%w", err)
	}
	if err := c.writeRegistry(stored); err != nil {
		return InstallResult{}, fmt.Errorf("保存插件失败：%w", err)
	}
	if err := c.reloadLocked(); err != nil {
		_ = c.writeRegistry(previousStored)
		_ = c.reloadLocked()
		return InstallResult{}, err
	}
	if len(newRecord.History) == 0 && exists && existing.PackagePath != "" && existing.PackagePath != filepath.Base(packagePath) {
		_ = os.Remove(filepath.Join(c.packageDir, filepath.Base(existing.PackagePath)))
	}
	for _, item := range c.List() {
		if item.Manifest.ID == manifest.Metadata.ID {
			return InstallResult{Plugin: item, Changed: true}, nil
		}
	}
	return InstallResult{}, errors.New("插件保存后未加载")
}

func retainRequestPackage(record registryRecord, next protocol.Manifest, digest string) ([]PackageVersion, error) {
	history := append([]PackageVersion(nil), record.History...)
	if record.PackageSHA256 == "" || record.PackagePath == "" {
		return history, nil
	}
	var previous protocol.Manifest
	if err := json.Unmarshal(record.Raw, &previous); err != nil {
		return nil, err
	}
	if len(previous.Contributes.Providers) == 0 {
		return history, nil
	}
	if len(next.Contributes.Providers) == 0 {
		return nil, kernel.NewAppError(kernel.CodeConflict, "已安装请求插件的新版本必须继续提供请求协议。")
	}
	if previous.Metadata.Version != next.Metadata.Version {
		history = append(history, PackageVersion{Version: previous.Metadata.Version, SHA256: record.PackageSHA256})
	} else if record.PackageSHA256 != digest {
		return nil, kernel.NewAppError(kernel.CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
	}
	for index, release := range history {
		if release.Version != next.Metadata.Version {
			continue
		}
		if release.SHA256 != digest {
			return nil, kernel.NewAppError(kernel.CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
		}
		return append(history[:index], history[index+1:]...), nil
	}
	return history, nil
}

func checkBuiltInReplacement(source string, previousRaw []byte, next protocol.Manifest) error {
	if !isBuiltInSource(source) {
		return nil
	}
	if isPaymentManifest(next) {
		var previous protocol.Manifest
		if err := json.Unmarshal(previousRaw, &previous); err != nil {
			return err
		}
		if len(previous.Contributes.PaymentProviders) > 0 {
			return nil
		}
	}
	return kernel.NewAppError(kernel.CodeConflict, "内置插件不能通过上传覆盖，请随影策版本更新。")
}

func isPaymentManifest(manifest protocol.Manifest) bool {
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	return len(manifest.Contributes.PaymentProviders) > 0 && (backend == "rpc" || backend == "wasm")
}

func isBuiltInSource(source string) bool {
	return source == OriginOfficial || source == OriginSystem
}

func writePluginFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
