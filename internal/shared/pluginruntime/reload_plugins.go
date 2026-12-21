package pluginruntime

import (
	"encoding/json"
	"fmt"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

func (c *Center) reloadLocked() (reloadErr error) {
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
	stored, err := c.readRegistry()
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
	c.plugins = plugins
	c.protocolRegistry = registry
	c.paymentRegistry = paymentRegistry
	return nil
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
	return result.Registry, nil
}

func markInvalid(plugins map[string]record, id string, message string) {
	item := plugins[id]
	item.Status = "invalid"
	item.Error = message
	plugins[id] = item
}
