package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	agentapp "mfncanvas/internal/modules/agent/application"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsapp "mfncanvas/internal/modules/channels/application"
	genmod "mfncanvas/internal/modules/generation"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
	"mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
	"mfncanvas/internal/shared/taskstate"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
)

// protocolRegistryLoader 返回唯一的插件协议注册表读取函数，装配期一旦未初始化即报错。
func protocolRegistryLoader(center *pluginruntime.Center) func() (*protocol.Registry, error) {
	return func() (*protocol.Registry, error) {
		if center == nil {
			return nil, channelssvc.ErrProtocolRegistryUnavailable
		}
		registry := center.ProtocolRegistry()
		if registry == nil {
			return nil, channelssvc.ErrProtocolRegistryUnavailable
		}
		return registry, nil
	}
}

type generationBootstrapDeps struct {
	store          *gorm.DB
	center         *pluginruntime.Center
	pool           *outbound.Pool
	runtime        *genmod.Runtime
	storageService storagesvc.Service
	storageRuntime *storageMod.Runtime
	usersApp       usersapp.Service
	logsApp        logsapp.Service
	workflowsApp   workflowsapp.Service
	channelsApp    channelsapp.Service
	pricing        billingsvc.Pricing
	settlement     billingsvc.SettlementSources
	protocols      func() (*protocol.Registry, error)
	policyHolder   *generationsvc.GenerationPolicyHolder
	metrics        *observability.Metrics
	agentNode      generationapp.AgentDeps
	onTaskTerminal func(taskID string, status taskstate.TaskStatus)
}

// generationTurnBudgetLimits 把 Agent 域轮次预算快照适配为生成域窄 DTO，供切线/确认复核本轮授权。
func generationTurnBudgetLimits(tx *gorm.DB, userID, agentTurnID string) (generationdto.TurnBudgetLimits, bool, error) {
	limits, found, err := agentapp.LookupTurnBudgetLimits(tx, userID, agentTurnID)
	if err != nil || !found {
		return generationdto.TurnBudgetLimits{}, found, err
	}
	return generationdto.TurnBudgetLimits{
		MaxCreditsMicrocredits: limits.MaxCreditsMicrocredits,
		MaxGenerationTasks:     limits.MaxGenerationTasks,
		MaxVideoSeconds:        limits.MaxVideoSeconds,
		ExpiresAt:              limits.ExpiresAt,
	}, true, nil
}

// newGenerationMediaDeps 构造生成域与内容审核共用的媒体读取/衍生发布端口，确保单源装配。
func newGenerationMediaDeps(storageService storagesvc.Service) generationapp.MediaDeps {
	return generationapp.MediaDeps{
		LoadGenerationMedia: func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
			resource, err := storageService.GetReadyResource(userID, resourceID)
			if err != nil {
				return generationsvc.GenerationMediaObject{}, fmt.Errorf("读取任务参考资源失败：%w", err)
			}
			owner := strings.TrimSpace(resource.UserID)
			return generationsvc.GenerationMediaObject{
				ID: resource.ID, OwnerID: owner, MimeType: resource.MimeType, Size: resource.Size,
				Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs,
				Ready: resource.Status == "ready", ObjectStorage: !storagesvc.ResourceStoredLocally(resource.Provider),
			}, nil
		},
		OpenGenerationMedia: func(ctx context.Context, object generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
			resource, err := storageService.GetReadyResource(object.OwnerID, object.ID)
			if err != nil {
				return nil, fmt.Errorf("读取任务参考资源失败：%w", err)
			}
			stream, err := storageService.OpenResourceRangeContext(kernel.EnsureContext(ctx), resource, "")
			if err != nil {
				return nil, fmt.Errorf("读取任务参考资源失败：%w", err)
			}
			if stream.Body == nil {
				return nil, errors.New("读取任务参考资源失败")
			}
			return stream.Body, nil
		},
		MediaByteLimit: func(tx *gorm.DB) (int64, error) {
			policy, err := settingssvc.ReadRuntimePolicy(tx)
			if err != nil {
				return 0, fmt.Errorf("读取运行时策略失败: %w", err)
			}
			limit := settingssvc.Megabytes(policy.Resource.ResourceUploadMB)
			if limit <= 0 {
				limit = settingssvc.Megabytes(settingssvc.DefaultRuntimePolicy().Resource.ResourceUploadMB)
			}
			return limit, nil
		},
		ProviderResourceURL: func(tx *gorm.DB, object generationsvc.GenerationMediaObject) (string, error) {
			resource, err := storageService.WithStore(tx).GetReadyResource(object.OwnerID, object.ID)
			if err != nil {
				return "", fmt.Errorf("读取任务参考资源失败：%w", err)
			}
			return storageService.WithStore(tx).ProviderResourceURL(resource, time.Time{})
		},
		PublishEphemeralMedia: storageService.PublishEphemeralProviderMedia,
	}
}

// newGenerationApplication 装配 generation 域的唯一应用实例：HTTP、worker、管理层全部共享它。
func newGenerationApplication(cfg generationBootstrapDeps) generationapp.Service {
	store := cfg.store
	agentDeps := cfg.agentNode
	if agentDeps.TurnBudgetLimits == nil {
		agentDeps.TurnBudgetLimits = generationTurnBudgetLimits
	}
	return generationapp.New(store, generationapp.Deps{
		Agent: agentDeps,
		Identity: generationapp.IdentityDeps{
			UserFromContext: func(ctx context.Context) (generationapp.Actor, bool) {
				user, ok := userssvc.UserFromContext(ctx)
				if !ok {
					return generationapp.Actor{}, false
				}
				return user.Actor(), true
			},
			UserActive: func(tx *gorm.DB, userID string) (bool, error) {
				return userssvc.UserActive(tx, userID)
			},
			LockActiveUserTx: func(tx *gorm.DB, userID string) (bool, error) {
				return userssvc.LockUserActiveTx(tx, userID)
			},
		},
		Settings: generationapp.SettingsDeps{
			FeatureEnabled: func(tx *gorm.DB, key string) (bool, error) {
				value, err := settingssvc.GetFeatureAvailability(tx)
				if err != nil {
					return false, err
				}
				return value.Enabled(key)
			},
			AgentStepLimits: func(tx *gorm.DB) (int64, int, error) {
				policy, err := settingssvc.ReadRuntimeResourcePolicy(tx)
				if err != nil {
					return 0, 0, err
				}
				return policy.AgentStepMaxOutputTokens, policy.AgentStepTimeoutSeconds, nil
			},
		},
		Channels: generationapp.ChannelDeps{
			GetModelChannel: func(tx *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
				channel, found, err := channelssvc.RuntimeChannel(tx, id)
				if err != nil || !found {
					return channelsdto.ChannelRuntime{}, found, err
				}
				return channel, true, nil
			},
			AcquireModelChannel: func(ctx context.Context, tx *gorm.DB, id string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				return cfg.channelsApp.AcquireChannelRuntime(ctx, tx, id, opts)
			},
			GetChannelModel: func(tx *gorm.DB, channelID, modelKey string) (generationapp.ChannelModel, bool, error) {
				row, found, err := channelssvc.GetChannelModel(tx, channelID, modelKey)
				if err != nil || !found {
					return generationapp.ChannelModel{}, found, err
				}
				return generationapp.ChannelModelFromChannelsDTO(row), true, nil
			},
			GetChannelModelByID: func(tx *gorm.DB, id string) (generationapp.ChannelModel, bool, error) {
				row, found, err := channelssvc.GetChannelModelByID(tx, id)
				if err != nil || !found {
					return generationapp.ChannelModel{}, found, err
				}
				return generationapp.ChannelModelFromChannelsDTO(row), true, nil
			},
			AttachChannelModelPriceTiers: func(tx *gorm.DB, row *generationapp.ChannelModel) error {
				if row == nil {
					return nil
				}
				loaded, found, err := channelssvc.LoadChannelModelForGeneration(tx, row.ID, row.ChannelID, row.ModelKey)
				if err != nil || !found {
					return err
				}
				if err := channelssvc.AttachChannelModelPriceTiers(tx, &loaded); err != nil {
					return err
				}
				*row = generationapp.ChannelModelFromChannelsDTO(loaded)
				return nil
			},
			ResolveStoredChannelModelCapability: func(tx *gorm.DB, row generationapp.ChannelModel) (*channelssvc.ModelCapabilityConfig, error) {
				db := tx
				if db == nil {
					db = store
				}
				loaded, found, err := channelssvc.LoadChannelModelForGeneration(db, row.ID, row.ChannelID, row.ModelKey)
				if err != nil {
					return nil, err
				}
				if !found {
					return nil, channelssvc.InvalidModelSelection("指定的模型不存在")
				}
				return cfg.channelsApp.ResolveStoredChannelModelCapability(loaded)
			},
			ResolveLogicalModelSelection: func(tx *gorm.DB, actor generationapp.Actor, logicalModelID string, input map[string]any, taskType, operation, requiredRouteID string) (map[string]any, *channelssvc.RoutedModel, error) {
				return cfg.channelsApp.ResolveLogicalModelTaskSelection(tx, actor.ID, logicalModelID, input, taskType, operation, requiredRouteID)
			},
			ResolveLogicalModelSelectionExcluding: func(tx *gorm.DB, actor generationapp.Actor, logicalModelID string, input map[string]any, taskType, operation string, excludeRouteIDs []string) (map[string]any, *channelssvc.RoutedModel, error) {
				return cfg.channelsApp.ResolveLogicalModelTaskSelectionExcluding(tx, actor.ID, logicalModelID, input, taskType, operation, excludeRouteIDs)
			},
			RecordRouteUpstreamFailure:        cfg.channelsApp.RecordLogicalRouteUpstreamFailure,
			RecordRouteUpstreamFailureWithKey: cfg.channelsApp.RecordLogicalRouteUpstreamFailureWithKey,
			RecordRouteSuccess:                cfg.channelsApp.RecordLogicalRouteSuccess,
			RecordChannelKeySuccess:           cfg.channelsApp.RecordChannelKeySuccess,
			MaxFailoverAttempts:               cfg.channelsApp.MaxFailoverAttempts,
			BuildChannelModelProtocolBinding: func(tx *gorm.DB, channel channelsdto.ChannelRuntime, modelKey string) (string, string) {
				return channelssvc.BuildChannelModelProtocolBinding(tx, channelssvc.ModelChannelFromRuntime(channel), modelKey)
			},
			IsDeclarativeProtocol: cfg.channelsApp.IsDeclarativeProtocol,
			ResolveSystemChannelModelSelection: func(store *gorm.DB, check func(string) (bool, error), actor generationapp.Actor, input map[string]any, taskType, operation string) (map[string]any, error) {
				return cfg.channelsApp.ResolveSystemChannelModelSelection(store, check, actor, input, taskType, operation)
			},
			ValidateTaskCapability:            cfg.channelsApp.ValidateTaskCapability,
			ValidateTaskCapabilityWithOptions: cfg.channelsApp.ValidateTaskCapabilityWithOptions,
			ChannelMediaTransport:             channelssvc.ChannelRuntimeMediaTransport,
			ApplyChannelModelOutboundAuth: func(req *http.Request, channel channelsdto.ChannelRuntime, modelKey string) error {
				return cfg.channelsApp.ApplyChannelModelOutboundAuth(req, channelssvc.ModelChannelFromRuntime(channel), modelKey)
			},
			ListAgentTextModels: func(ctx context.Context, userID string) ([]channelssvc.AgentTextModelInfo, error) {
				return cfg.channelsApp.WithContext(ctx).ListAgentTextModels(userID)
			},
			ResolveAgentTextModel: func(ctx context.Context, userID, model, channelID, providerModelKey string, excludeRouteIDs []string) (channelssvc.AgentTextModelInfo, error) {
				return cfg.channelsApp.WithContext(ctx).ResolveAgentTextModel(userID, model, channelID, providerModelKey, excludeRouteIDs)
			},
		},
		Workflows: generationapp.WorkflowDeps{
			PrepareWorkflow: func(tx *gorm.DB, ctx context.Context, actor generationapp.Actor, channel channelsdto.ChannelRuntime, row generationapp.ChannelModel, entry generationapp.WorkflowEntry, input generationapp.WorkflowRunInput, billingOrderID string, credits float64) (generationapp.WorkflowPreparation, error) {
				prepared, err := cfg.workflowsApp.PrepareChannelModelWorkflow(
					tx, ctx,
					actor,
					channel,
					workflowsapp.ChannelModel{ModelKey: row.ModelKey, Protocol: row.Protocol, ProtocolRelease: row.ProtocolRelease, ChannelLabel: row.ChannelLabel},
					workflowsEntryFromGenerationEntry(entry),
					workflowRunInputFromGeneration(input),
					billingOrderID, credits,
				)
				if err != nil {
					return generationapp.WorkflowPreparation{}, err
				}
				return generationapp.WorkflowPreparation{
					TaskID: prepared.TaskID, Existing: prepared.Existing,
					Result: generationapp.WorkflowTaskResult{ID: prepared.Result.ID, Status: prepared.Result.Status},
				}, nil
			},
			SubmitWorkflow: func(store *gorm.DB, ctx context.Context, actor generationapp.Actor, channel channelsdto.ChannelRuntime, row generationapp.ChannelModel, entry generationapp.WorkflowEntry, input generationapp.WorkflowRunInput, taskID, billingOrderID string, credits float64) (generationapp.WorkflowTaskResult, error) {
				result, err := cfg.workflowsApp.SubmitPreparedChannelModelWorkflow(
					store, ctx,
					actor,
					channel,
					workflowsapp.ChannelModel{ModelKey: row.ModelKey, Protocol: row.Protocol, ProtocolRelease: row.ProtocolRelease, ChannelLabel: row.ChannelLabel},
					workflowsEntryFromGenerationEntry(entry),
					workflowRunInputFromGeneration(input),
					taskID, billingOrderID, credits,
				)
				if err != nil {
					return generationapp.WorkflowTaskResult{}, err
				}
				return generationapp.WorkflowTaskResult{ID: result.ID, Status: result.Status}, nil
			},
			RequireWorkflowPluginForUser: cfg.workflowsApp.RequireWorkflowPluginForUser,
			QueryWorkflow: func(tx *gorm.DB, ctx context.Context, actor generationapp.Actor, taskID string) (generationapp.WorkflowTaskResult, error) {
				result, err := cfg.workflowsApp.GetWorkflowTask(tx, ctx, actor, taskID)
				if err != nil {
					return generationapp.WorkflowTaskResult{}, err
				}
				return generationapp.WorkflowTaskResult{ID: result.ID, Status: result.Status}, nil
			},
			WorkflowTaskNotFound: func(err error) bool { return errors.Is(err, workflowssvc.ErrWorkflowTaskNotFound) },
		},
		Billing: generationapp.BillingDeps{
			QuotePrice: cfg.pricing.QuoteInTx,
			QuoteModelPrice: func(tx *gorm.DB, req billingsvc.QuoteRequest) error {
				_, err := cfg.pricing.QuoteInTx(tx, req)
				return err
			},
			ReserveBillingForModel: func(tx *gorm.DB, req billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
				order, err := cfg.pricing.ReserveBillingForModelInTx(tx, req)
				if err != nil || order == nil {
					return nil, err
				}
				return generationapp.BillingOrderViewFromBilling(order), nil
			},
			GetBillingOrder: func(tx *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				order, err := billingsvc.GetBillingOrder(tx, orderID)
				if err != nil || order == nil {
					return nil, err
				}
				return generationapp.BillingOrderViewFromBilling(order), nil
			},
			BatchGetBillingOrders: func(tx *gorm.DB, orderIDs []string) (map[string]*generationdto.BillingOrderView, error) {
				orders, err := billingsvc.GetBillingOrdersByIDs(tx, orderIDs)
				if err != nil {
					return nil, err
				}
				result := make(map[string]*generationdto.BillingOrderView, len(orders))
				for id, order := range orders {
					result[id] = generationapp.BillingOrderViewFromBilling(order)
				}
				return result, nil
			},
			UpdateBillingOrderTaskID: func(tx *gorm.DB, orderID, taskID string) error {
				return billingsvc.UpdateBillingOrderTaskID(tx, orderID, taskID)
			},
			MarkBillingRunning:           billingsvc.MarkBillingRunning,
			BillingFailureRequiresReview: cfg.settlement.BillingFailureRequiresReview,
			RecordBillingTokenUsage: func(tx *gorm.DB, orderID string, usageBody []byte) error {
				return cfg.pricing.RecordBillingTokenUsageInTx(tx, orderID, usageBody)
			},
			FinalizeTaskOutcomeInTx:     cfg.settlement.FinalizeTaskOutcomeInTx,
			LockTaskSettlementAccountTx: billingsvc.LockTaskSettlementAccountInTx,
			ApplyRouteSwitch: func(tx *gorm.DB, req billingsvc.RouteSwitchRequest) (*billingsvc.RouteSwitchResult, error) {
				return cfg.pricing.ApplyRouteSwitchInTx(tx, req)
			},
			HeldCreditsForAgentTurn: billingsvc.HeldCreditsForAgentTurn,
			ParseTokenUsage:         cfg.pricing.ParseTokenUsage,
		},
		Logs: generationapp.LogDeps{
			TaskAnalyticsMeta: func(tx *gorm.DB, task generationdto.TaskLogSnapshot, channelID, channelName, modelKey, capability string, videoSeconds int) logssvc.ProviderAnalyticsContext {
				info := logsTaskInfoFromGeneration(task)
				meta := cfg.logsApp.TaskProviderAnalytics(tx, &info, channelID, channelName, modelKey, capability)
				if videoSeconds > 0 {
					meta.VideoSeconds = videoSeconds
				}
				return meta
			},
			EnsureFailedAttemptLogged: func(tx *gorm.DB, ctx context.Context, task generationdto.TaskLogSnapshot, cause error) {
				cfg.logsApp.EnsureFailedProviderAttemptLogged(tx, ctx, logsTaskInfoFromGeneration(task), cause)
			},
			LogUpstreamCall: func(ctx context.Context, entry generationdto.TaskLogEntry) {
				cfg.logsApp.LogUpstreamCall(ctx, logsCallFromGenerationEntry(entry))
			},
			DocumentLooksSuccessful: func(tx *gorm.DB, orderID string) (bool, error) {
				return logssvc.BillingOrderHasSuccessfulCreate(tx, orderID)
			},
			LookupLogTask: func(tx *gorm.DB, logID string) (string, string, bool, error) {
				logItem, err := logssvc.GetAPICallLog(tx, logID)
				if err != nil || logItem == nil {
					return "", "", false, err
				}
				return logItem.TaskID, logItem.UserID, true, nil
			},
			LookupLogMeta: func(tx *gorm.DB, logID string) (generationdto.APICallLogMeta, bool, error) {
				logItem, err := logssvc.GetAPICallLog(tx, logID)
				if err != nil || logItem == nil {
					return generationdto.APICallLogMeta{}, false, err
				}
				return generationdto.APICallLogMeta{
					ID: logItem.ID, UserID: logItem.UserID, TaskID: logItem.TaskID,
					Capability: logItem.Capability, ProviderRequestID: logItem.ProviderRequestID,
				}, true, nil
			},
		},
		Storage: generationapp.StorageDeps{
			WithQuota: cfg.storageRuntime.WithQuota,
			// 建单事务内只做无锁配额预检；配额锁已在 createTask 最外层先于事务获取。
			AdmitMediaTaskCreate: func(tx *gorm.DB, userID string, estimatedTaskBytes int64) error {
				return cfg.storageService.WithStore(tx).AdmitMediaTaskCreateInTx(tx, userID, estimatedTaskBytes)
			},
			StoreGeneratedResource: func(ctx context.Context, tx *gorm.DB, userID, mime string, data []byte, width, height int, durationMs int64) (generationdto.StoredResource, error) {
				opCtx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), 2*time.Minute)
				defer cancel()
				stored, err := cfg.storageService.WithStore(tx).StoreGeneratedResourceContext(opCtx, userID, mime, data, width, height, durationMs)
				if err != nil {
					return generationdto.StoredResource{}, err
				}
				return generationdto.StoredResource{
					ID: stored.ID, URL: stored.URL, StorageKey: stored.StorageKey, Bytes: stored.Bytes,
					MimeType: stored.MimeType, Width: stored.Width, Height: stored.Height, DurationMs: stored.DurationMs,
				}, nil
			},
			StoreGeneratedResourceFile: func(ctx context.Context, tx *gorm.DB, userID, mime, filePath string, size int64, width, height int, durationMs int64) (generationdto.StoredResource, error) {
				opCtx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), 2*time.Minute)
				defer cancel()
				stored, err := cfg.storageService.WithStore(tx).StoreGeneratedResourceFromFileContext(opCtx, userID, mime, filePath, size, width, height, durationMs)
				if err != nil {
					return generationdto.StoredResource{}, err
				}
				return generationdto.StoredResource{
					ID: stored.ID, URL: stored.URL, StorageKey: stored.StorageKey, Bytes: stored.Bytes,
					MimeType: stored.MimeType, Width: stored.Width, Height: stored.Height, DurationMs: stored.DurationMs,
				}, nil
			},
			GetReadyResource: func(tx *gorm.DB, userID, resourceID string) (generationdto.ReadyResource, error) {
				resource, err := cfg.storageService.WithStore(tx).GetReadyResource(userID, resourceID)
				if err != nil {
					return generationdto.ReadyResource{}, err
				}
				return generationdto.ReadyResource{
					ID: resource.ID, URL: storagesvc.ResourceFileURL(resource.ID), StorageKey: storagesvc.ResourceStorageKey(resource.ID),
					MimeType: resource.MimeType, Size: resource.Size, Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs,
				}, nil
			},
			BatchGetReadyResources: func(tx *gorm.DB, userID string, resourceIDs []string) (map[string]generationdto.ReadyResource, error) {
				resources, err := cfg.storageService.WithStore(tx).BatchGetReadyResources(userID, resourceIDs)
				if err != nil {
					return nil, err
				}
				out := make(map[string]generationdto.ReadyResource, len(resources))
				for id, resource := range resources {
					out[id] = generationdto.ReadyResource{
						ID: resource.ID, URL: storagesvc.ResourceFileURL(resource.ID), StorageKey: storagesvc.ResourceStorageKey(resource.ID),
						MimeType: resource.MimeType, Size: resource.Size, Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs,
					}
				}
				return out, nil
			},
			SaveGenerationAsset: cfg.usersApp.SaveGenerationAsset,
			GeneratedFileByteLimit: func(tx *gorm.DB) (int64, error) {
				policy, err := settingssvc.ReadRuntimePolicy(tx)
				if err != nil {
					return 0, fmt.Errorf("读取运行时策略失败: %w", err)
				}
				return settingssvc.Megabytes(policy.Resource.GeneratedFileMB), nil
			},
			ReleaseUnreferencedResource: func(ctx context.Context, userID, resourceID string) (bool, error) {
				opCtx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), time.Minute)
				defer cancel()
				outcome, err := cfg.storageService.ReleaseUnreferencedResource(opCtx, userID, resourceID)
				if err != nil {
					return false, err
				}
				return outcome == storagesvc.ResourceReleaseRetained, nil
			},
		},
		Media: newGenerationMediaDeps(cfg.storageService),
		Runtime: generationapp.RuntimeDeps{
			Wake:             cfg.runtime.Wake,
			NotifyTerminal:   cfg.runtime.Notify,
			OnTaskTerminal:   cfg.onTaskTerminal,
			TryMedia:         cfg.runtime.TryMedia,
			RunWorker:        cfg.runtime.Run,
			ProtocolRegistry: cfg.protocols,
			Pool:             cfg.pool,
			PolicyHolder:     cfg.policyHolder,
		},
		Admin: generationapp.AdminDeps{
			AppendAdminAudit: func(tx *gorm.DB, actorID, action, resourceType, resourceID, summary string, details map[string]any) {
				if err := audit.AppendAdminAudit(tx, actorID, action, resourceType, resourceID, summary, details); err != nil {
					slog.Error("append admin audit failed", "action", action, "targetType", resourceType, "targetId", resourceID, "err", err)
				}
			},
			AdminCheck: func(actor generationapp.Actor) error {
				if strings.TrimSpace(actor.Role) != string(usersdto.UserRoleAdmin) {
					return kernel.Forbidden("权限不足")
				}
				return nil
			},
		},
		Metrics: cfg.metrics,
	})
}

func logsTaskInfoFromGeneration(task generationdto.TaskLogSnapshot) logsapp.TaskInfo {
	return logsapp.TaskInfo{
		ID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, UserID: task.UserID,
		Type: task.Type, Status: task.Status, MediaStage: task.MediaStage,
		Prompt: task.Prompt, Operation: task.Operation, Model: task.Model,
		ProviderRequestID: task.ProviderRequestID, BillingOrderID: task.BillingOrderID,
		InputJSON: task.InputJSON, ResultJSON: task.ResultJSON,
		ProtocolBindingJSON: task.ProtocolBindingJSON, RouteRun: task.RouteRun, StartedAt: task.StartedAt,
	}
}

func logsCallFromGenerationEntry(entry generationdto.TaskLogEntry) logsdto.ApiCallLog {
	return logsdto.ApiCallLog{
		UserID: entry.UserID, TaskID: entry.TaskID,
		TraceID: entry.TraceID, RequestID: entry.RequestID, BillingOrderID: entry.BillingOrderID,
		Source: entry.Source, Path: entry.Path, Method: entry.Method, RequestKind: entry.RequestKind,
		Model: entry.Model, ChannelID: entry.ChannelID,
		ChannelKeyID: entry.ChannelKeyID, ChannelKeyMasked: entry.ChannelKeyMasked,
		Capability: entry.Capability, StatusCode: entry.StatusCode, DurationMs: entry.DurationMs, FirstTokenMs: entry.FirstTokenMs,
		RequestBody: entry.RequestBody, ResponseBody: entry.ResponseBody, Error: entry.Error,
		UpstreamURL: entry.UpstreamURL, RequestContentType: entry.RequestContentType,
		Billable: entry.Billable, VideoSeconds: entry.VideoSeconds, RouteRun: entry.RouteRun,
		GenerationContentJSON: entry.GenerationContentJSON,
	}
}

func workflowsEntryFromGenerationEntry(entry generationapp.WorkflowEntry) workflowsapp.WorkflowEntry {
	return workflowsapp.WorkflowEntry{
		Provider: entry.Provider, Kind: entry.Kind, WorkflowID: entry.WorkflowID, Title: entry.Title,
		Capability: entry.Capability, Enabled: entry.Enabled, Fields: entry.Fields,
		WorkflowJSON: entry.WorkflowJSON, WorkflowGraph: entry.WorkflowGraph,
	}
}

func workflowRunInputFromGeneration(input generationapp.WorkflowRunInput) workflowssvc.WorkflowRunInput {
	return workflowssvc.WorkflowRunInput{
		ExpectedCapability: input.ExpectedCapability, Prompt: input.Prompt, SystemPrompt: input.SystemPrompt,
		FieldValues: input.FieldValues, ReferenceImages: input.ReferenceImages, ReferenceVideos: input.ReferenceVideos,
		ReferenceAudios: input.ReferenceAudios, Mask: input.Mask, Size: input.Size, Quality: input.Quality,
		TransparentBackground: input.TransparentBackground, Count: input.Count, VideoSeconds: input.VideoSeconds,
		VideoQuality: input.VideoQuality, VideoGenerateAudio: input.VideoGenerateAudio, VideoWatermark: input.VideoWatermark,
		AudioVoice: input.AudioVoice, AudioFormat: input.AudioFormat, AudioSpeed: input.AudioSpeed,
		AudioInstructions: input.AudioInstructions, Source: input.Source, SourceID: input.SourceID,
		NodeID: input.NodeID, ClientTaskID: input.ClientTaskID,
		IdempotencyKey: input.IdempotencyKey, RequestHash: input.RequestHash,
	}
}
