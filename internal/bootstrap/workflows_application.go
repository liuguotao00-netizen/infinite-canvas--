package bootstrap

import (
	"context"
	"errors"
	channelsapp "mfncanvas/internal/modules/channels/application"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	adminapp "mfncanvas/internal/modules/admin/application"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	workflows "mfncanvas/internal/modules/workflows"
	workflowsapp "mfncanvas/internal/modules/workflows/application"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingssvc "mfncanvas/internal/modules/settings/service"
	usersapp "mfncanvas/internal/modules/users/application"
)

// newWorkflowsApplication 在装配层向 workflows 域注入渠道/计费/日志/审核/用户等窄能力。
func newWorkflowsApplication(store *gorm.DB, settingsApp settingsapp.Service, channelsApp channelsapp.Service, logsApp logsapp.Service, pluginsApp adminapp.Plugins, poller *workflows.Poller, pool *outbound.Pool, settlement billingsvc.SettlementSources, storageService storagesvc.Service, pricing billingsvc.Pricing, usersApp usersapp.Service, moderateInput func(ctx context.Context, userID string, texts, imageURLs []string) error) workflowsapp.Service {
	return workflowsapp.New(store, workflowsapp.Deps{
		UserFromContext: func(ctx context.Context) (workflowsapp.Actor, bool) {
			user, ok := userssvc.UserFromContext(ctx)
			return user.Actor(), ok
		},
		UserDisplayNameByID: func(store *gorm.DB, userID string) (string, error) {
			accounts, err := userssvc.AuthAccountsByIDs(store, []string{userID})
			if err != nil {
				return "", err
			}
			if account, ok := accounts[userID]; ok {
				return account.Username, nil
			}
			return "", nil
		},
		ClearSystemBridgeConfig: settingsApp.EditBridgeConfigTx,
		Poller:                  poller,
		Pool:                    pool,
		SafeProxyHTTPClient: func() *http.Client {
			return pool.OutboundHTTPClient(5 * time.Minute)
		},
		SelectModelChannel: func(store *gorm.DB, modelName string) (channelsdto.ChannelRuntime, error) {
			return channelssvc.SelectRuntimeModelChannel(store, modelName, "")
		},
		AcquireChannelRuntime: channelsApp.AcquireChannelRuntime,
		ModerateInput: func(ctx context.Context, texts []string, imageURLs []string) error {
			if moderateInput == nil {
				return nil
			}
			userID := ""
			if user, ok := userssvc.UserFromContext(ctx); ok {
				userID = user.ID
			}
			return moderateInput(ctx, userID, texts, imageURLs)
		},
		ListEnabledModels:  channelssvc.EnabledModelKeysByCapability,
		LoadSystemChannels: channelssvc.ListRuntimeChannels,
		HydrateChannels:    channelssvc.HydrateRuntimeChannels,
		BuildModelChannelURL: func(channel channelsdto.ChannelRuntime, path string) string {
			return channelssvc.BuildRuntimeChannelURL(channel, path)
		},
		IsGeminiChannel: channelssvc.IsRuntimeGeminiChannel,
		SetModelChannelAuthHeader: func(req *http.Request, channel channelsdto.ChannelRuntime) {
			channelssvc.SetRuntimeChannelAuthHeader(req, channel)
		},
		IsDeclarativeProtocol: channelsApp.IsDeclarativeProtocol,
		ResolveSystemChannelModelSelection: func(store *gorm.DB, check func(string) (bool, error), actor workflowsapp.Actor, input map[string]any, taskType string, operation string) (map[string]any, error) {
			return channelsApp.ResolveSystemChannelModelSelection(store, check, actor, input, taskType, operation)
		},
		FeatureEnabled: func(store *gorm.DB, key string) (bool, error) {
			value, err := settingssvc.GetFeatureAvailability(store)
			if err != nil {
				return false, err
			}
			return value.Enabled(key)
		},
		WorkflowAgentSettings: func(store *gorm.DB) (workflowsapp.WorkflowAgentSettings, error) {
			settings, err := settingssvc.ReadWorkflowAgentSettings(store)
			if err != nil {
				return workflowsapp.WorkflowAgentSettings{}, err
			}
			return workflowsapp.WorkflowAgentSettings{
				SystemPrompt: settings.SystemPrompt,
			}, nil
		},
		UserCanUseRemoteChannel: channelsApp.UserCanUseRemoteModelChannel,
		RequirePluginForUser:    pluginsApp.RequirePluginForUserInTx,
		PluginStateForUser: func(tx *gorm.DB, actorID string, admin bool, pluginID string) (bool, bool, error) {
			db := tx
			if db == nil {
				db = store
			}
			actor := usersdto.Actor{ID: strings.TrimSpace(actorID)}
			if admin {
				actor = usersdto.Actor{Role: "admin"}
			}
			state, err := pluginsApp.PluginStateForUserInTx(db, actor, pluginID)
			if err != nil {
				var appErr *kernel.AppError
				if errors.As(err, &appErr) && appErr.Status == http.StatusNotFound {
					return false, false, nil
				}
				return false, false, err
			}
			return state.PlatformAvailable, state.EffectiveEnabled, nil
		},
		ReserveBillingForModel: func(store *gorm.DB, req workflowsapp.ReserveBillingRequest) (*workflowsapp.BillingOrder, error) {
			order, err := pricing.ReserveBillingForModelInTx(store, billingsvc.ReserveBillingRequest{
				UserID: req.UserID, IdempotencyKey: req.IdempotencyKey, ModelKey: req.ModelKey, Capability: req.Capability,
				ChannelID: req.ChannelID, Quantity: req.Quantity, Context: req.Context, ImageInputs: req.ImageInputs, ImageOutputs: req.ImageOutputs,
				ReferenceVideoCount: req.ReferenceVideoCount, ReferenceVideoSeconds: req.ReferenceVideoSeconds, TaskID: req.TaskID, Scene: req.Scene,
				PriceTierID: req.PriceTierID,
			})
			if err != nil || order == nil {
				return nil, err
			}
			return &workflowsapp.BillingOrder{ID: order.ID, BillingMode: order.BillingMode, Capability: order.Capability, Quantity: order.Quantity, Status: order.Status}, nil
		},
		RecordBillingTokenUsage: func(store *gorm.DB, orderID string, responseBody []byte) error {
			return pricing.RecordBillingTokenUsageInTx(store, orderID, responseBody)
		},
		MarkBillingRunning: billingsvc.MarkBillingRunning,
		GetBillingOrder: func(store *gorm.DB, orderID string) (*workflowsapp.BillingOrder, error) {
			order, err := billingsvc.GetBillingOrder(store, orderID)
			if err != nil || order == nil {
				return nil, err
			}
			return &workflowsapp.BillingOrder{ID: order.ID, BillingMode: order.BillingMode, Capability: order.Capability, Quantity: order.Quantity, Status: order.Status}, nil
		},
		UpdateBillingOrderTaskID: func(store *gorm.DB, orderID, taskID string) error {
			return billingsvc.UpdateBillingOrderTaskID(store, orderID, taskID)
		},
		RecordWorkflowImageBillingUsage: generationsvc.RecordWorkflowImageBillingUsage,
		LockTaskSettlementAccountInTx:   billingsvc.LockTaskSettlementAccountInTx,
		FinalizeTaskOutcomeInTx: func(tx *gorm.DB, orderID string, outcome workflowsapp.WorkflowBillingOutcome) error {
			ev := outcome.Evidence
			return settlement.FinalizeTaskOutcomeInTx(tx, orderID, billingdto.TaskSettlementOutcome{
				Status: outcome.Status, Reason: outcome.Reason, Review: outcome.Review,
				ProviderRequestID: outcome.ProviderRequestID,
				Evidence: billingdto.SettlementEvidence{
					TaskType: ev.TaskType, ModelKey: ev.ModelKey, ChannelID: ev.ChannelID, Capability: ev.Capability,
					BillingMode: ev.BillingMode, ProviderRequestID: ev.ProviderRequestID,
					AudioDurationMs: ev.AudioDurationMs, AudioEvidenceSource: ev.AudioEvidenceSource, AudioEvidenceError: ev.AudioEvidenceError,
					VideoSeconds: ev.VideoSeconds, ReferenceVideoSeconds: ev.ReferenceVideoSeconds,
					SubmissionOutcome: ev.SubmissionOutcome, UpstreamSucceeded: ev.UpstreamSucceeded, UpstreamFailed: ev.UpstreamFailed,
					ResultPersistenceFailed: ev.ResultPersistenceFailed, MediaRecovery: ev.MediaRecovery, Delivered: ev.Delivered,
					ProviderSubmitted: ev.ProviderSubmitted, Summary: ev.Summary, RecordedAt: ev.RecordedAt,
				},
			})
		},
		StoreTaskResultMedia: func(ctx context.Context, store *gorm.DB, record generationsvc.WorkflowTaskRecord, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
			opCtx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), 2*time.Minute)
			defer cancel()
			stored, err := storageService.WithStore(store).StoreGeneratedResourceContext(opCtx, record.UserID, mime, data, meta.Width, meta.Height, meta.DurationMs)
			if err != nil {
				return generationsvc.StoredResultRef{}, err
			}
			return generationsvc.StoredResultRef{
				Url: stored.URL, StorageKey: stored.StorageKey, Bytes: stored.Bytes, MimeType: stored.MimeType,
				Width: stored.Width, Height: stored.Height, DurationMs: stored.DurationMs,
			}, nil
		},
		StoreTaskResultMediaFile: func(ctx context.Context, store *gorm.DB, record generationsvc.WorkflowTaskRecord, mime string, filePath string, size int64, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
			opCtx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), 2*time.Minute)
			defer cancel()
			stored, err := storageService.WithStore(store).StoreGeneratedResourceFromFileContext(opCtx, record.UserID, mime, filePath, size, meta.Width, meta.Height, meta.DurationMs)
			if err != nil {
				return generationsvc.StoredResultRef{}, err
			}
			return generationsvc.StoredResultRef{
				Url: stored.URL, StorageKey: stored.StorageKey, Bytes: stored.Bytes, MimeType: stored.MimeType,
				Width: stored.Width, Height: stored.Height, DurationMs: stored.DurationMs,
			}, nil
		},
		GetReadyResourceMeta: func(tx *gorm.DB, userID, resourceID string) (workflowsapp.ReadyResourceMeta, error) {
			db := tx
			if db == nil {
				db = store
			}
			resource, err := storageService.WithStore(db).GetReadyResource(userID, resourceID)
			if err != nil {
				return workflowsapp.ReadyResourceMeta{}, err
			}
			return workflowsapp.ReadyResourceMeta{
				ID: resource.ID, UserID: resource.UserID, Width: resource.Width, Height: resource.Height,
				DurationMs: resource.DurationMs, Size: resource.Size, MimeType: resource.MimeType,
			}, nil
		},
		LogAPICall: func(store *gorm.DB, ctx context.Context, entry workflowsapp.LogEntry) error {
			return logsApp.LogAPICall(store, ctx, logsModelFromWorkflowEntry(entry))
		},
		LogUpstreamCall: func(ctx context.Context, entry workflowsapp.LogEntry) {
			logsApp.LogUpstreamCall(ctx, logsModelFromWorkflowEntry(entry))
		},
		WithProviderAnalytics: func(ctx context.Context, meta workflowsapp.ProviderLogMeta) context.Context {
			return logsapp.WithProviderAnalytics(ctx, logssvc.ProviderAnalyticsContext{
				UserID: meta.UserID, UserDisplayName: meta.UserDisplayName,
				ChannelID: meta.ChannelID, ChannelName: meta.ChannelName,
				ChannelKeyID: meta.ChannelKeyID, ChannelKeyMasked: meta.ChannelKeyMasked,
				Model: meta.Model, Capability: meta.Capability, BillingOrderID: meta.BillingOrderID,
				APICallProtocol: logsdto.APICallProtocol{
					ProtocolPluginID:      meta.ProtocolPluginID,
					ProtocolPluginName:    meta.ProtocolPluginName,
					ProtocolPluginVersion: meta.ProtocolPluginVersion,
					ProtocolProviderID:    meta.ProtocolProviderID,
				},
			})
		},
	})
}

func logsModelFromWorkflowEntry(entry workflowsapp.LogEntry) logsdto.ApiCallLog {
	return logsdto.ApiCallLog{
		APICallProtocol: logsdto.APICallProtocol{
			ProtocolPluginID:      entry.ProtocolPluginID,
			ProtocolPluginName:    entry.ProtocolPluginName,
			ProtocolPluginVersion: entry.ProtocolPluginVersion,
			ProtocolProviderID:    entry.ProtocolProviderID,
		},
		UserID: entry.UserID, TaskID: entry.TaskID,
		TraceID: entry.TraceID, RequestID: entry.RequestID, RouteRun: entry.RouteRun,
		BillingOrderID: entry.BillingOrderID, Source: entry.Source, Path: entry.Path, Method: entry.Method,
		UpstreamURL: entry.UpstreamURL,
		Model:       entry.Model, ChannelID: entry.ChannelID,
		ChannelKeyID: entry.ChannelKeyID, ChannelKeyMasked: entry.ChannelKeyMasked,
		Capability: entry.Capability, RequestKind: entry.RequestKind, StatusCode: entry.StatusCode,
		DurationMs: entry.DurationMs, RequestBody: entry.RequestBody, ResponseBody: entry.ResponseBody,
		Error: entry.Error, Billable: entry.Billable,
	}
}
