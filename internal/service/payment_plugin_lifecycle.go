package service

import (
	"fmt"
	"strings"
)

// PaymentPluginManifest 用于生命周期检查的支付插件清单片段（Wave 1 接入 protocol.Manifest）。
type PaymentPluginManifest struct {
	PluginID      string
	PluginVersion string
	ProviderCount int
}

func EnsurePaymentPluginLifecycle(current, next PaymentPluginManifest) error {
	if next.ProviderCount == 0 {
		return nil
	}
	if strings.TrimSpace(current.PluginID) == "" {
		return nil
	}
	if strings.TrimSpace(current.PluginVersion) == strings.TrimSpace(next.PluginVersion) {
		return nil
	}
	count, err := repositoryActivePaymentOrderCountForPlugin(current.PluginID, current.PluginVersion)
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", current.PluginID, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能升级", current.PluginID, count)
	}
	return nil
}

func EnsurePaymentPluginCanBeRemoved(pluginID string) error {
	pluginID = strings.TrimSpace(pluginID)
	if pluginID == "" {
		return nil
	}
	count, err := repositoryActivePaymentOrderCountForPlugin(pluginID, "")
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", pluginID, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能卸载", pluginID, count)
	}
	return nil
}

// repositoryActivePaymentOrderCountForPlugin 由 payment_plugin_lifecycle_repo.go 实现，便于单测注入。
var repositoryActivePaymentOrderCountForPlugin = func(pluginID, pluginVersion string) (int64, error) {
	return activePaymentOrderCountForPlugin(pluginID, pluginVersion)
}
