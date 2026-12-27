package pluginruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/shared/protocol"
	paymentsdk "mfncanvas/payment-sdk"
)

const unpackedReadyFileName = ".ready"

func (c *Center) reloadLocked() error {
	return c.reloadWithContextLocked(context.Background())
}

func (c *Center) reloadWithContextLocked(ctx context.Context) error {
	stored, remoteRev, err := c.readRegistryLocked(ctx)
	if err != nil {
		return err
	}
	return c.applyReloadLocked(ctx, stored, remoteRev)
}

func (c *Center) applyReloadLocked(ctx context.Context, stored []registryRecord, remoteRev int64) (reloadErr error) {
	defer func() {
		if c.reloadObserver == nil {
			return
		}
		if reloadErr != nil {
			c.reloadObserver("error")
			return
		}
		c.reloadObserver("ok")
	}()
	packageErrors, err := c.ensurePackagesMaterializedLocked(ctx, stored)
	if err != nil {
		return err
	}
	registry, err := protocol.NewRegistry()
	if err != nil {
		return err
	}
	plugins := make(map[string]record, len(stored))
	for _, row := range stored {
		if row.Withdrawn {
			continue
		}
		if pkgErr := packageErrors[row.ID]; pkgErr != "" {
			item := c.prepareStoredRecord(row, registry)
			if item.Error == "" {
				item.Error = pkgErr
				item.Status = "invalid"
				item.Metadata.Enabled = false
				item.Metadata.UnavailableReason = pkgErr
			}
			plugins[row.ID] = item
			continue
		}
		plugins[row.ID] = c.prepareStoredRecord(row, registry)
	}
	for id, item := range plugins {
		// 第一阶段的单包解析/摘要/发行版注册失败已隔离为 invalid，不拖垮其他插件。
		if item.Error != "" {
			if item.Status == "" {
				item.Status = "invalid"
			}
			plugins[id] = item
			continue
		}
		var manifest protocol.Manifest
		if err := json.Unmarshal(item.Raw, &manifest); err != nil {
			item.Status = "invalid"
			item.Error = err.Error()
			plugins[id] = item
			continue
		}
		if len(manifest.Contributes.PaymentProviders) > 0 {
			backend := strings.TrimSpace(manifest.Runtime.Backend)
			if item.Source == OriginUploaded && strings.HasPrefix(backend, "host:") {
				item.Status = "invalid"
				item.Error = "上传支付插件不能使用宿主内置执行器"
				plugins[id] = item
				continue
			}
			if backend != "" && !strings.EqualFold(backend, "rpc") {
				item.Status = "invalid"
				item.Error = "支付插件仅支持 rpc 运行时"
				plugins[id] = item
				continue
			}
		}
		if len(manifest.Contributes.Providers) == 0 && len(manifest.Contributes.Workflows) > 0 && len(manifest.Contributes.PaymentProviders) == 0 && len(manifest.Contributes.SMSProviders) == 0 {
			if item.Metadata.Enabled {
				item.Status = "enabled"
			} else {
				item.Status = "disabled"
			}
			plugins[id] = item
			continue
		}
		if (len(manifest.Contributes.PaymentProviders) > 0 || len(manifest.Contributes.SMSProviders) > 0) && len(manifest.Contributes.Providers) == 0 {
			if item.Metadata.Enabled {
				item.Status = "enabled"
			} else {
				item.Status = "disabled"
			}
			plugins[id] = item
			continue
		}
		// 安装包协议既写入发行版（RegisterRelease），也登记到当前注册表供 Resolve。
		adapters, loadErr := protocol.LoadInstalledProviders(item.Raw)
		if loadErr != nil {
			item.Status = "invalid"
			item.Metadata.Enabled = false
			item.Metadata.UnavailableReason = loadErr.Error()
			item.Error = loadErr.Error()
			_ = registry.Register(protocol.UnavailableAdapter{Info: item.Metadata})
			plugins[id] = item
			continue
		}
		if !item.Metadata.Enabled {
			item.Status = "disabled"
			for _, adapter := range adapters {
				info := adapter.Metadata()
				info.Enabled = false
				_ = registry.Register(protocol.UnavailableAdapter{Info: info})
			}
			plugins[id] = item
			continue
		}
		failed := false
		for _, adapter := range adapters {
			if err := registry.Register(adapter); err != nil {
				item.Error = err.Error()
				failed = true
			}
		}
		if failed {
			item.Status = "invalid"
			plugins[id] = item
			continue
		}
		item.Status = "enabled"
		plugins[id] = item
	}
	paymentRegistry, err := c.buildPaymentRegistry(plugins)
	if err != nil {
		return err
	}
	for id, item := range plugins {
		plugins[id] = item.withViewCache()
	}
	c.snap.Store(&runtimeSnapshot{plugins: plugins, protocol: registry, payment: paymentRegistry})
	c.localRevision.Store(remoteRev)
	c.gcUnpackedPackagesLocked(stored)
	return nil
}

// gcUnpackedPackagesLocked 在新原子快照发布后，清理不再被任何活跃插件或其历史发行版引用的过期 unpacked/<sha256>/ 目录；
// 宽限期（默认 30s）严格从目录首次脱离活跃快照（unpackedUnreferencedAt）起算，
// 彻底杜绝已运行超过 30s 的插件热切升级/卸载瞬间被 0ms 误删。
func (c *Center) gcUnpackedPackagesLocked(stored []registryRecord) {
	if c.unpackedDir == "" {
		return
	}
	if c.unpackedUnreferencedAt == nil {
		c.unpackedUnreferencedAt = make(map[string]time.Time)
	}
	keep := make(map[string]struct{})
	for _, row := range stored {
		if row.Withdrawn {
			continue
		}
		for _, digest := range collectRecordPackageDigests(row) {
			keep[digest] = struct{}{}
			delete(c.unpackedUnreferencedAt, digest)
		}
	}
	entries, err := os.ReadDir(c.unpackedDir)
	if err != nil {
		return
	}
	now := time.Now()
	if c.nowFn != nil {
		now = c.nowFn()
	}
	grace := c.unpackedGCGracePeriod
	present := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !isValidSHA256Hex(name) {
			continue
		}
		normalized := strings.ToLower(name)
		present[normalized] = struct{}{}
		if _, referenced := keep[normalized]; referenced {
			continue
		}
		targetDir := filepath.Join(c.unpackedDir, name)
		if grace > 0 {
			firstUnref, tracked := c.unpackedUnreferencedAt[normalized]
			if !tracked {
				c.unpackedUnreferencedAt[normalized] = now
				continue
			}
			if now.Sub(firstUnref) < grace {
				continue
			}
		}
		if os.RemoveAll(targetDir) == nil {
			delete(c.unpackedUnreferencedAt, normalized)
		}
	}
	for digest := range c.unpackedUnreferencedAt {
		if _, exists := present[digest]; !exists {
			delete(c.unpackedUnreferencedAt, digest)
		}
	}
}

// ensurePackagesMaterializedLocked 确保所有活跃插件及其历史发行版的包文件已落盘到本地内容寻址缓存
// （packageDir/<sha256>.yingce-plugin）并原子解包至不可变目录（unpacked/<sha256>/）。
// 单包缺失或损坏会隔离到返回 map 中标记为 invalid；基础设施/上下文错误直接返回以保护旧快照。
func (c *Center) ensurePackagesMaterializedLocked(ctx context.Context, stored []registryRecord) (map[string]string, error) {
	pkgErrors := make(map[string]string)
	materialized := make(map[string]struct{})
	for _, row := range stored {
		if row.Withdrawn {
			continue
		}
		digests := collectRecordPackageDigests(row)
		for _, digest := range digests {
			if _, done := materialized[digest]; done {
				continue
			}
			data, found, err := c.ensurePackageArchiveCached(ctx, digest)
			if err != nil {
				if errors.Is(err, ErrBlobNotFound) {
					pkgErrors[row.ID] = fmt.Sprintf("共享存储缺少插件包体 %s", digest)
					break
				}
				return nil, err
			}
			if !found {
				// 无 store 单机模式下本地包缺失时交由后续 prepareStoredRecord 沿既有逻辑处理。
				continue
			}
			if _, err := c.materializeUnpackedPackage(digest, data); err != nil {
				pkgErrors[row.ID] = fmt.Sprintf("解包插件 %s 失败: %v", digest, err)
				break
			}
			materialized[digest] = struct{}{}
		}
	}
	return pkgErrors, nil
}

func collectRecordPackageDigests(row registryRecord) []string {
	var digests []string
	seen := make(map[string]struct{})
	add := func(raw string) {
		normalized := normalizeSHA256Hex(raw)
		if normalized == "" {
			return
		}
		if _, dup := seen[normalized]; dup {
			return
		}
		seen[normalized] = struct{}{}
		digests = append(digests, normalized)
	}
	if row.Source == OriginUploaded || strings.HasSuffix(strings.ToLower(strings.TrimSpace(row.PackagePath)), ".yingce-plugin") {
		add(row.PackageSHA256)
	}
	for _, release := range row.History {
		add(release.SHA256)
	}
	return digests
}

// ensurePackageArchiveCached 确保 packageDir/<digest>.yingce-plugin 存在且 SHA-256 完整；
// 配置 RegistryStore 时，若本地缺失或摘要异常会自动从 PG 拉取并原子落盘。
func (c *Center) ensurePackageArchiveCached(ctx context.Context, digest string) ([]byte, bool, error) {
	normalized := normalizeSHA256Hex(digest)
	if normalized == "" {
		return nil, false, nil
	}
	pkgPath := filepath.Join(c.packageDir, normalized+".yingce-plugin")
	if data, err := os.ReadFile(pkgPath); err == nil && pluginHash(data) == normalized {
		return data, true, nil
	}
	if c.store == nil {
		return nil, false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	blob, err := c.store.GetBlob(ctx, normalized)
	if err != nil {
		return nil, false, err
	}
	if pluginHash(blob) != normalized {
		return nil, false, fmt.Errorf("共享存储插件包 %s 摘要校验失败", normalized)
	}
	if _, err := writePluginFile(pkgPath, blob, normalized); err != nil {
		return nil, false, fmt.Errorf("写入本地插件包缓存 %s 失败: %w", normalized, err)
	}
	return blob, true, nil
}

// materializeUnpackedPackage 将插件包不可变解包至 unpacked/<sha256>/：
// 先写入同文件系统临时目录并落盘 .ready 哨兵，再原子 os.Rename 发布；
// 绝不对已有在用 <sha256> 目录执行 os.RemoveAll，彻底消除并发重载/共享卷删在用目录风险。
func (c *Center) materializeUnpackedPackage(digest string, data []byte) (string, error) {
	normalized := normalizeSHA256Hex(digest)
	if normalized == "" {
		return "", errors.New("插件包 SHA-256 摘要无效")
	}
	targetDir := filepath.Join(c.unpackedDir, normalized)
	if unpackedPackageReady(targetDir, normalized) {
		return targetDir, nil
	}
	if pluginHash(data) != normalized {
		return "", fmt.Errorf("插件包 %s 完整性校验失败", normalized)
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(c.unpackedDir, 0o700); err != nil {
		return "", fmt.Errorf("创建插件解包根目录失败: %w", err)
	}
	tmpDir, err := os.MkdirTemp(c.unpackedDir, ".unpack-"+normalized[:12]+"-*")
	if err != nil {
		return "", fmt.Errorf("创建插件临时解包目录失败: %w", err)
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	wroteManifest := false
	for name, content := range pkg.Files {
		if content == nil || strings.HasSuffix(name, "/") {
			continue
		}
		clean := path.Clean(strings.TrimSpace(name))
		if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
			return "", fmt.Errorf("插件包包含非法路径 %q", name)
		}
		dst := filepath.Join(tmpDir, filepath.FromSlash(clean))
		if !strings.HasPrefix(dst, tmpDir+string(filepath.Separator)) {
			return "", fmt.Errorf("插件包路径越界 %q", name)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return "", err
		}
		perm := os.FileMode(0o600)
		if strings.HasPrefix(clean, "backend/") {
			perm = 0o700
		}
		if err := os.WriteFile(dst, content, perm); err != nil {
			return "", fmt.Errorf("写入插件解包文件 %s 失败: %w", clean, err)
		}
		if clean == manifestFileName {
			wroteManifest = true
		}
	}
	if !wroteManifest && len(pkg.ManifestRaw) > 0 {
		if err := os.WriteFile(filepath.Join(tmpDir, manifestFileName), pkg.ManifestRaw, 0o600); err != nil {
			return "", fmt.Errorf("写入插件清单失败: %w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmpDir, unpackedReadyFileName), []byte(normalized+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("写入插件解包就绪标记失败: %w", err)
	}
	if err := os.Rename(tmpDir, targetDir); err != nil {
		// 并发竞态下另一协程或实例可能已完成同一不可变摘要目录的原子发布：直接复用，绝不删除 targetDir。
		if unpackedPackageReady(targetDir, normalized) {
			return targetDir, nil
		}
		return "", fmt.Errorf("原子发布不可变插件解包目录 %s 失败: %w", normalized, err)
	}
	cleanupTmp = false
	return targetDir, nil
}

func unpackedPackageReady(targetDir, digest string) bool {
	readyRaw, err := os.ReadFile(filepath.Join(targetDir, unpackedReadyFileName))
	if err != nil || strings.TrimSpace(string(readyRaw)) != digest {
		return false
	}
	info, err := os.Stat(filepath.Join(targetDir, manifestFileName))
	return err == nil && info.Mode().IsRegular()
}

// prepareStoredRecord 解析并校验单个已存储插件；任一步失败只把该插件标记为 invalid。
func (c *Center) prepareStoredRecord(row registryRecord, registry *protocol.Registry) record {
	rec := record{
		Raw: row.Raw, Source: row.Source, FileName: row.FileName,
		PackagePath: row.PackagePath, PackageSHA256: row.PackageSHA256,
		InstalledAt: row.InstalledAt, UpdatedAt: row.UpdatedAt, Status: "invalid",
		History: row.History,
	}
	var manifest protocol.Manifest
	if err := json.Unmarshal(row.Raw, &manifest); err != nil {
		rec.Error = fmt.Sprintf("decode plugin %s: %v", row.ID, err)
		return rec
	}
	metadata := manifest.Metadata
	rec.Metadata = metadata
	if strings.TrimSpace(metadata.ID) == "" {
		rec.Error = fmt.Sprintf("plugin %s has no metadata id", row.ID)
		return rec
	}
	packageSHA256 := strings.TrimSpace(row.PackageSHA256)
	if packageSHA256 == "" && strings.TrimSpace(row.PackagePath) == "" {
		packageSHA256 = pluginHash(row.Raw)
	}
	rec.PackageSHA256 = packageSHA256
	rec.SHA256 = packageSHA256
	data := row.Raw
	if row.PackagePath != "" && len(manifest.Contributes.Providers) > 0 {
		current := PackageVersion{Version: metadata.Version, SHA256: packageSHA256}
		releases := append([]PackageVersion{current}, row.History...)
		for _, release := range releases {
			verified, err := c.VerifiedRequestManifest(metadata.ID, release, metadata.Enabled)
			if err != nil {
				rec.Error = err.Error()
				rec.Metadata.Enabled = false
				rec.Metadata.UnavailableReason = err.Error()
				return rec
			}
			raw, err := json.Marshal(verified)
			if err != nil {
				rec.Error = err.Error()
				return rec
			}
			if release == current {
				data = raw
			}
			adapters, err := protocol.LoadInstalledProviders(raw)
			if err != nil {
				rec.Error = err.Error()
				return rec
			}
			selectable := metadata.Enabled && !row.Withdrawn
			if err := registry.RegisterRelease(metadata.ID, release.Version, release.SHA256, release == current, selectable, adapters, verified.Contributes.Workflows); err != nil {
				rec.Error = err.Error()
				return rec
			}
		}
	}
	rec.Raw = data
	return rec
}

// buildPaymentRegistry 通过启动时注入的支付 builder 构建注册表。
// pluginruntime 不直接依赖支付实现；builder 返回的 invalid/digest 在视图缓存生成前统一回写插件状态。
func (c *Center) buildPaymentRegistry(plugins map[string]record) (PaymentRegistry, error) {
	if c.paymentBuilder == nil {
		for id, item := range plugins {
			if item.Status != "enabled" || !item.Metadata.Enabled {
				continue
			}
			var manifest protocol.Manifest
			if err := json.Unmarshal(item.Raw, &manifest); err == nil && len(manifest.Contributes.PaymentProviders) > 0 {
				return nil, fmt.Errorf("支付插件构建器尚未初始化（插件 %s）", id)
			}
		}
		return nil, nil
	}
	specs := make([]PaymentPluginSpec, 0, len(plugins))
	for id, item := range plugins {
		var manifest protocol.Manifest
		if err := json.Unmarshal(item.Raw, &manifest); err != nil {
			continue
		}
		specs = append(specs, PaymentPluginSpec{
			ID:            id,
			Enabled:       item.Status == "enabled" && manifest.Metadata.Enabled,
			Manifest:      manifest,
			PackagePath:   item.PackagePath,
			PackageSHA256: item.PackageSHA256,
		})
	}
	result, err := c.paymentBuilder(c.packageDir, specs)
	if err != nil {
		return nil, err
	}
	for id, digest := range result.Digests {
		item, ok := plugins[id]
		if !ok {
			continue
		}
		item.PackageSHA256 = digest
		item.SHA256 = digest
		plugins[id] = item
	}
	for id, message := range result.Invalid {
		markInvalid(plugins, id, message)
	}
	if result.Registry == nil {
		return nil, nil
	}
	configFieldsByProvider := collectPaymentManifestConfigFields(plugins, result.Invalid)
	if len(configFieldsByProvider) == 0 {
		return result.Registry, nil
	}
	return &manifestConfigPaymentRegistry{
		base:         result.Registry,
		configFields: configFieldsByProvider,
	}, nil
}

// collectPaymentManifestConfigFields 从已启用且有效的支付插件清单中提取各支付 Provider 的配置字段，
// 确保宿主管理端配置表单直接以插件 manifest.Configuration.Fields 为准。
func collectPaymentManifestConfigFields(plugins map[string]record, invalid map[string]string) map[string][]paymentsdk.ConfigField {
	byProvider := make(map[string][]paymentsdk.ConfigField)
	for id, item := range plugins {
		if item.Status != "enabled" || invalid[id] != "" {
			continue
		}
		var manifest protocol.Manifest
		if err := json.Unmarshal(item.Raw, &manifest); err != nil {
			continue
		}
		if !manifest.Metadata.Enabled || len(manifest.Contributes.PaymentProviders) == 0 {
			continue
		}
		fields := configFieldsFromManifest(manifest)
		if len(fields) == 0 {
			continue
		}
		for _, contribution := range manifest.Contributes.PaymentProviders {
			providerID := strings.TrimSpace(contribution.ID)
			if providerID == "" {
				continue
			}
			byProvider[providerID] = clonePaymentConfigFields(fields)
		}
	}
	return byProvider
}

func configFieldsFromManifest(manifest protocol.Manifest) []paymentsdk.ConfigField {
	if len(manifest.Configuration.Fields) == 0 {
		return nil
	}
	fields := make([]paymentsdk.ConfigField, 0, len(manifest.Configuration.Fields))
	for _, field := range manifest.Configuration.Fields {
		name := strings.TrimSpace(field.Name)
		if name == "" {
			continue
		}
		fieldType := strings.TrimSpace(field.Type)
		if fieldType == "" {
			fieldType = "string"
		}
		label := strings.TrimSpace(field.Label)
		if label == "" {
			label = name
		}
		fields = append(fields, paymentsdk.ConfigField{
			Name:        name,
			Type:        fieldType,
			Label:       label,
			Required:    field.Required,
			Secret:      field.Secret,
			Default:     manifestFieldDefaultString(field.Default),
			Description: strings.TrimSpace(field.Description),
		})
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func manifestFieldDefaultString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

func clonePaymentConfigFields(fields []paymentsdk.ConfigField) []paymentsdk.ConfigField {
	if len(fields) == 0 {
		return nil
	}
	out := make([]paymentsdk.ConfigField, len(fields))
	copy(out, fields)
	return out
}

type manifestConfigPaymentRegistry struct {
	base         PaymentRegistry
	configFields map[string][]paymentsdk.ConfigField
}

func (r *manifestConfigPaymentRegistry) Get(id string) (paymentsdk.Provider, bool) {
	provider, ok := r.base.Get(id)
	if !ok || provider == nil {
		return nil, false
	}
	return r.wrapProvider(provider), true
}

func (r *manifestConfigPaymentRegistry) Descriptors() []paymentsdk.Descriptor {
	items := r.base.Descriptors()
	out := make([]paymentsdk.Descriptor, len(items))
	for i, desc := range items {
		out[i] = r.enrichDescriptor(desc)
	}
	return out
}

func (r *manifestConfigPaymentRegistry) Providers() []paymentsdk.Provider {
	items := r.base.Providers()
	out := make([]paymentsdk.Provider, len(items))
	for i, provider := range items {
		out[i] = r.wrapProvider(provider)
	}
	return out
}

func (r *manifestConfigPaymentRegistry) wrapProvider(provider paymentsdk.Provider) paymentsdk.Provider {
	if provider == nil {
		return nil
	}
	fields := r.configFields[strings.TrimSpace(provider.Descriptor().ID)]
	if len(fields) == 0 {
		return provider
	}
	return manifestConfigPaymentProvider{Provider: provider, configFields: clonePaymentConfigFields(fields)}
}

func (r *manifestConfigPaymentRegistry) enrichDescriptor(desc paymentsdk.Descriptor) paymentsdk.Descriptor {
	if fields := r.configFields[strings.TrimSpace(desc.ID)]; len(fields) > 0 {
		desc.ConfigFields = clonePaymentConfigFields(fields)
	}
	return desc
}

type manifestConfigPaymentProvider struct {
	paymentsdk.Provider
	configFields []paymentsdk.ConfigField
}

func (p manifestConfigPaymentProvider) Descriptor() paymentsdk.Descriptor {
	desc := p.Provider.Descriptor()
	desc.ConfigFields = clonePaymentConfigFields(p.configFields)
	return desc
}

func markInvalid(plugins map[string]record, id string, message string) {
	item := plugins[id]
	item.Status = "invalid"
	item.Error = message
	plugins[id] = item
}
