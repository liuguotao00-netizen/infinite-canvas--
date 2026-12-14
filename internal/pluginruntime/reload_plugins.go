package pluginruntime

import (
	"encoding/json"
	"fmt"
	"strings"

	"mfncanvas/internal/protocol"
)

func (c *Center) reloadLocked() error {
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
		var manifest protocol.Manifest
		if err := json.Unmarshal(row.Raw, &manifest); err != nil {
			return fmt.Errorf("decode plugin %s: %w", row.ID, err)
		}
		metadata := manifest.Metadata
		if strings.TrimSpace(metadata.ID) == "" {
			return fmt.Errorf("plugin %s has no metadata id", row.ID)
		}
		packageSHA256 := strings.TrimSpace(row.PackageSHA256)
		if packageSHA256 == "" && strings.TrimSpace(row.PackagePath) == "" {
			packageSHA256 = pluginHash(row.Raw)
		}
		data := row.Raw
		if row.PackagePath != "" && len(manifest.Contributes.Providers) > 0 {
			current := PackageVersion{Version: metadata.Version, SHA256: packageSHA256}
			releases := append([]PackageVersion{current}, row.History...)
			for _, release := range releases {
				verified, err := c.VerifiedRequestManifest(metadata.ID, release, metadata.Enabled)
				if err != nil {
					return err
				}
				raw, err := json.Marshal(verified)
				if err != nil {
					return err
				}
				if release == current {
					data = raw
				}
				adapters, err := protocol.LoadInstalledProviders(raw, nil)
				if err != nil {
					return err
				}
				selectable := metadata.Enabled && !row.Withdrawn
				if err := registry.RegisterRelease(metadata.ID, release.Version, release.SHA256, release == current, selectable, adapters, verified.Contributes.Workflows); err != nil {
					return err
				}
			}
		}
		plugins[row.ID] = record{
			Raw: data, Metadata: metadata, Source: row.Source, FileName: row.FileName,
			PackagePath: row.PackagePath, PackageSHA256: packageSHA256, SHA256: packageSHA256,
			InstalledAt: row.InstalledAt, UpdatedAt: row.UpdatedAt, Status: "invalid",
			History: row.History,
		}
	}
	for id, item := range plugins {
		var manifest protocol.Manifest
		if err := json.Unmarshal(item.Raw, &manifest); err != nil {
			item.Error = err.Error()
			plugins[id] = item
			continue
		}
		if len(manifest.Contributes.PaymentProviders) > 0 && item.Source == OriginUploaded {
			backend := strings.TrimSpace(manifest.Runtime.Backend)
			if strings.HasPrefix(backend, "host:") {
				item.Status = "invalid"
				item.Error = "上传支付插件不能使用宿主内置执行器"
				plugins[id] = item
				continue
			}
			if backend != "" && !strings.EqualFold(backend, "rpc") && backend != "wasm" {
				item.Status = "invalid"
				item.Error = "上传支付插件必须声明 rpc 或 wasm 后端"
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
		// 与影策一致：安装包协议既写入发行版（RegisterRelease），也登记到当前注册表供 Resolve。
		adapters, loadErr := protocol.LoadInstalledProviders(item.Raw, nil)
		if loadErr != nil {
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
			plugins[id] = item
			continue
		}
		item.Status = "enabled"
		plugins[id] = item
	}
	paymentRegistry, err := buildPaymentRegistry(c.packageDir, plugins)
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