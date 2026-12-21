package payment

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

func (p *Lifecycle) CheckUpgrade(current, next PaymentPluginManifest) error {
	if next.ProviderCount == 0 {
		return nil
	}
	if strings.TrimSpace(next.PluginID) == "" || strings.TrimSpace(next.PluginVersion) == "" {
		return fmt.Errorf("支付插件缺少插件标识或版本号")
	}
	if strings.TrimSpace(current.PluginID) == "" {
		return nil
	}
	if strings.TrimSpace(current.PluginVersion) == "" {
		return fmt.Errorf("当前支付插件缺少版本号")
	}
	if strings.TrimSpace(current.PluginVersion) == strings.TrimSpace(next.PluginVersion) {
		return nil
	}
	count, err := p.count(current.PluginID, current.PluginVersion)
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", current.PluginID, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能升级", current.PluginID, count)
	}
	return nil
}

func (p *Lifecycle) CheckRemoval(pluginID string) error {
	pluginID = strings.TrimSpace(pluginID)
	if pluginID == "" {
		return nil
	}
	count, err := p.count(pluginID, "")
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", pluginID, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能卸载", pluginID, count)
	}
	return nil
}

type Lifecycle struct {
	count func(string, string) (int64, error)
}

func NewLifecycle(count func(string, string) (int64, error)) *Lifecycle {
	return &Lifecycle{count: count}
}
