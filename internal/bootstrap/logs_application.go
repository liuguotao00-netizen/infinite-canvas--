package bootstrap

import (
	"context"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/pluginruntime"
)

// newLogsApplication 装配基础层 logs 域应用服务（仅注入日志写入、成本估算与协议元信息所需的最小端口；
// 管理端 API 日志分页/水合/CSV 导出/清理已全部上移至顶层 admin/application.APILogs）。
func newLogsApplication(store *gorm.DB, plugins *pluginruntime.Center, metrics *observability.Metrics) logsapp.Service {
	protocolMeta := generationapp.NewProtocolMetaResolver(plugins)
	return logsapp.New(store, logsapp.Deps{
		Metrics: metrics,
		ProviderRequestKindFromContext: func(ctx interface{ Value(any) any }) string {
			if c, ok := ctx.(context.Context); ok {
				return generationsvc.ProviderRequestKindFromContext(c)
			}
			return ""
		},
		UsersByIDs: func(store *gorm.DB, ids []string) (map[string]logsapp.UserInfo, error) {
			accounts, err := userssvc.AuthAccountsByIDs(store, ids)
			if err != nil {
				return nil, err
			}
			out := make(map[string]logsapp.UserInfo, len(accounts))
			for id, account := range accounts {
				out[id] = logsapp.UserInfo{Username: account.Username}
			}
			return out, nil
		},
		BillingOrdersByIDs: func(store *gorm.DB, ids []string) (map[string]logsapp.BillingOrderInfo, error) {
			orders, err := billingsvc.BillingOrderLogSnapshotsByIDs(store, ids)
			if err != nil {
				return nil, err
			}
			out := make(map[string]logsapp.BillingOrderInfo, len(orders))
			for id, order := range orders {
				out[id] = logsapp.BillingOrderInfo{
					UserID: order.UserID, ChannelID: order.ChannelID, Status: order.Status,
					ReservedAmountMicrocredits: order.ReservedAmountMicrocredits,
					ActualAmountMicrocredits:   order.ActualAmountMicrocredits,
				}
			}
			return out, nil
		},
		ResourceIDFromReference: storagesvc.ResourceIDFromLogReference,
		PriceTiers: func(store *gorm.DB, channelID, modelKey string) ([]logsapp.PriceTier, error) {
			tiers, err := channelssvc.ChannelPriceTiersForLog(store, channelID, modelKey)
			if err != nil {
				return nil, err
			}
			out := make([]logsapp.PriceTier, 0, len(tiers))
			for _, tier := range tiers {
				out = append(out, logsapp.PriceTier{
					Enabled: tier.Enabled, PriceConfigured: tier.PriceConfigured, Currency: tier.Currency,
					UnitPriceMicrocredits:            tier.UnitPriceMicrocredits,
					InputTokenPriceMicrocredits:      tier.InputTokenPriceMicrocredits,
					OutputTokenPriceMicrocredits:     tier.OutputTokenPriceMicrocredits,
					CachedTokenPriceMicrocredits:     tier.CachedTokenPriceMicrocredits,
					CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
				})
			}
			return out, nil
		},
		ClassifyTaskError: func(err error) logsapp.TaskErrorInfo {
			info := generationsvc.ClassifyTaskLogError(err)
			return logsapp.TaskErrorInfo{Path: info.Path, ErrorCode: info.ErrorCode, StatusCode: info.StatusCode}
		},
		ProtocolAnalyticsMeta: func(providerID, digest, bindingJSON string) logsapp.ProtocolMeta {
			meta := protocolMeta.ProtocolAnalyticsMeta(providerID, digest, bindingJSON)
			return logsapp.ProtocolMeta{
				PluginID: meta.PluginID, PluginName: meta.PluginName,
				PluginVersion: meta.PluginVersion, ProviderID: meta.ProviderID,
			}
		},
		CapabilityFromTaskType: channelssvc.CapabilityFromTaskType,
	})
}
