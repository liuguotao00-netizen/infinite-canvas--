package pluginruntime

import (
	"mfncanvas/internal/shared/protocol"
	paymentsdk "mfncanvas/payment-sdk"
)

// PaymentPluginSpec 是插件运行时向支付域提供的只读插件快照。
// 插件运行时只负责发现、校验与物料化；支付 Provider 的构造由支付模块实现并通过 builder 注入，
// 从依赖方向上避免 pluginruntime 反向依赖 service/payment。
type PaymentPluginSpec struct {
	ID            string
	Enabled       bool
	Manifest      protocol.Manifest
	PackagePath   string
	PackageSHA256 string
}

// PaymentRegistry 是支付 Provider 注册表的最小只读契约，*payment.Registry 直接满足该接口。
type PaymentRegistry interface {
	Get(id string) (paymentsdk.Provider, bool)
	Descriptors() []paymentsdk.Descriptor
	Providers() []paymentsdk.Provider
}

// PaymentBuildResult 汇总一次支付插件刷新的结果：
// - Registry：可用 Provider 注册表；
// - Invalid：需要标记为 invalid 的插件及原因；
// - Digests：包内容哈希回填，用于持久化并保证后续完整性校验一致。
type PaymentBuildResult struct {
	Registry PaymentRegistry
	Invalid  map[string]string
	Digests  map[string]string
}

// PaymentRegistryBuilder 由支付模块在启动时注入，用于根据插件快照构建注册表。
type PaymentRegistryBuilder func(packageDir string, plugins []PaymentPluginSpec) (PaymentBuildResult, error)

type Option func(*Center)

// WithPaymentRegistryBuilder 显式注入支付注册表构建器，避免插件运行时硬编码支付领域实现。
func WithPaymentRegistryBuilder(builder PaymentRegistryBuilder) Option {
	return func(c *Center) {
		c.paymentBuilder = builder
	}
}
