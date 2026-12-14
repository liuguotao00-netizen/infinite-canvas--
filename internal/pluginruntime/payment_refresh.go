package pluginruntime

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"mfncanvas/internal/protocol"
	"mfncanvas/internal/service/payment"
)

func buildPaymentRegistry(packageDir string, plugins map[string]record) (*payment.Registry, error) {
	providers := make([]payment.Provider, 0)
	seen := map[string]struct{}{}
	for id, item := range plugins {
		if item.Status != "enabled" || !item.Metadata.Enabled {
			continue
		}
		var manifest protocol.Manifest
		if err := json.Unmarshal(item.Raw, &manifest); err != nil {
			continue
		}
		if len(manifest.Contributes.PaymentProviders) == 0 {
			continue
		}
		backend := strings.TrimSpace(manifest.Runtime.Backend)
		if backend != "" && !strings.EqualFold(backend, "rpc") {
			markInvalid(plugins, id, "支付插件仅支持 rpc 运行时")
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
				item.PackageSHA256 = digest
				item.SHA256 = digest
				plugins[id] = item
			}
			if expected := strings.TrimSpace(item.PackageSHA256); !strings.EqualFold(pluginHash(packageData), expected) {
				markInvalid(plugins, id, "支付插件包完整性校验失败")
				continue
			}
			runtimeDir, materializeErr := materializePaymentBackendFromPackage(packageDir, digest, backendEntry, packageData)
			if materializeErr != nil {
				markInvalid(plugins, id, materializeErr.Error())
				continue
			}
			for _, contribution := range manifest.Contributes.PaymentProviders {
				providerID := strings.TrimSpace(contribution.ID)
				if providerID == "" {
					return nil, fmt.Errorf("支付插件 %s 缺少 provider id", manifest.Metadata.ID)
				}
				if _, dup := seen[providerID]; dup {
					return nil, fmt.Errorf("重复支付 Provider：%s", providerID)
				}
				seen[providerID] = struct{}{}
				provider, err := payment.NewRPCProvider(payment.DescriptorFromManifest(manifest, contribution), runtimeDir, backendEntry)
				if err != nil {
					markInvalid(plugins, id, err.Error())
					continue
				}
				providers = append(providers, provider)
			}
			continue
		}
		if !os.IsNotExist(pkgErr) {
			markInvalid(plugins, id, pkgErr.Error())
			continue
		}
		commandHint := strings.TrimSpace(manifest.Runtime.CommandHint)
		if commandHint == "" {
			commandHint = commandHintFromManifest(manifest)
		}
		if commandHint == "" {
			markInvalid(plugins, id, "支付插件缺少 runtime.commandHint 或可安装的 .yingce-plugin 包")
			continue
		}
		command, err := payment.ResolvePluginCommand(commandHint)
		if err != nil {
			markInvalid(plugins, id, err.Error())
			continue
		}
		for _, contribution := range manifest.Contributes.PaymentProviders {
			providerID := strings.TrimSpace(contribution.ID)
			if providerID == "" {
				return nil, fmt.Errorf("支付插件 %s 缺少 provider id", manifest.Metadata.ID)
			}
			if _, dup := seen[providerID]; dup {
				return nil, fmt.Errorf("重复支付 Provider：%s", providerID)
			}
			seen[providerID] = struct{}{}
			provider, err := payment.NewExecRPCProvider(payment.DescriptorFromManifest(manifest, contribution), command)
			if err != nil {
				markInvalid(plugins, id, err.Error())
				continue
			}
			providers = append(providers, provider)
		}
	}
	if len(providers) == 0 {
		return payment.NewRegistry()
	}
	return payment.NewRegistry(providers...)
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

func toPaymentNotify(value protocol.ManifestPaymentResponse) payment.NotificationResponse {
	return payment.NotificationResponse{Status: value.Status, ContentType: value.ContentType, Body: value.Body}
}

func markInvalid(plugins map[string]record, id string, message string) {
	item := plugins[id]
	item.Status = "invalid"
	item.Error = message
	plugins[id] = item
}