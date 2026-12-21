package bootstrap

import (
	"context"

	"gorm.io/gorm"

	analytics "mfncanvas/internal/modules/analytics"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	logsdto "mfncanvas/internal/modules/logs/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/pluginruntime"
)

// newLogsApplication 在装配层把各模块公开窄能力注入 logs 域应用服务。
func newLogsApplication(store *gorm.DB, plugins *pluginruntime.Center, metrics *observability.Metrics) logsapp.Service {
	protocolMeta := generationapp.NewProtocolMetaResolver(plugins)
	return logsapp.New(store, logsapp.Deps{
		Metrics: metrics,
		UserFromContext: func(ctx context.Context) (logsapp.Actor, bool) {
			user, ok := userssvc.UserFromContext(ctx)
			return logsapp.Actor{ID: user.ID, Role: string(user.Role)}, ok
		},
		NormalizeAnalyticsFilter: func(q logsapp.AnalyticsQuery) logsdto.AnalyticsFilter {
			return analytics.NormalizeFilter(analytics.Query{
				From: q.From, To: q.To, TZ: q.TZ, UserID: q.UserID,
				Model: q.Model, ChannelID: q.ChannelID, Capability: q.Capability,
			})
		},
		ProviderRequestKindFromContext: generationsvc.ProviderRequestKindFromContext,
		HistoricalChannelNames:         channelssvc.HistoricalSystemChannelNames,
		UserDirectory:                  userssvc.Directory,
		ChannelDirectory:               channelssvc.Directory,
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
		TaskSnapshotsByIDs: func(store *gorm.DB, ids []string) ([]logsapp.TaskInfo, error) {
			tasks, err := generationsvc.APICallLogTaskLogSnapshots(store, ids)
			if err != nil {
				return nil, err
			}
			out := make([]logsapp.TaskInfo, 0, len(tasks))
			for _, task := range tasks {
				out = append(out, logsTaskInfoFromSnapshot(task))
			}
			return out, nil
		},
		TaskSnapshotByID: func(store *gorm.DB, id string) (*logsapp.TaskInfo, error) {
			task, err := generationsvc.TaskLogSnapshotByID(store, id)
			if err != nil || task == nil {
				return nil, err
			}
			info := logsTaskInfoFromSnapshot(*task)
			return &info, nil
		},
		ResourcesByIDs:          storagesvc.ResourcesForLog,
		ResourceForUser:         storagesvc.ResourceForLogUser,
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
		ParseTaskInputMap: generationsvc.ParseTaskInputMap,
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

func logsTaskInfoFromSnapshot(task generationsvc.TaskLogSnapshot) logsapp.TaskInfo {
	return logsapp.TaskInfo{
		ID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, UserID: task.UserID,
		Type: task.Type, Status: task.Status, MediaStage: task.MediaStage,
		Prompt: task.Prompt, Operation: task.Operation, Model: task.Model,
		ProviderRequestID: task.ProviderRequestID, BillingOrderID: task.BillingOrderID,
		InputJSON: task.InputJSON, ResultJSON: task.ResultJSON,
		ProtocolBindingJSON: task.ProtocolBindingJSON, RouteRun: task.RouteRun, StartedAt: task.StartedAt,
	}
}
