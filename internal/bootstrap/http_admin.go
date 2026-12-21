package bootstrap

import (
	authdto "mfncanvas/internal/modules/auth/dto"
	authsvc "mfncanvas/internal/modules/auth/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"

	gorm "gorm.io/gorm"

	context "context"

	sql "database/sql"

	json "encoding/json"

	adminhandler "mfncanvas/internal/modules/admin/handler"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminsvc "mfncanvas/internal/modules/admin/service"

	channels "mfncanvas/internal/modules/channels"
	channelsapp "mfncanvas/internal/modules/channels/application"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagehandler "mfncanvas/internal/modules/storage/handler"
	storagesvc "mfncanvas/internal/modules/storage/service"

	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"

	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"

	authapp "mfncanvas/internal/modules/auth/application"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	logsapp "mfncanvas/internal/modules/logs/application"
)

func bindAdminHTTP(store *gorm.DB, billing billingBindings, usersApp usersapp.Service, authApp authapp.Service, redisManager *platformredis.Manager, logsApp logsapp.Service, generationApp generationapp.Service, storageHTTP storagehandler.Endpoints, channelsApp channelsapp.Service, userDetail adminsvc.UserDetailAggregator) adminhandler.Endpoints {
	return adminhandler.Endpoints{
		WriteResourceFile: storageHTTP.WriteResourceFile,
		UserFromContext: func(ctx context.Context) (adminhandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		AdminUseCases: adminhandler.AdminUseCases{
			ListPromptCategories: func() []adminhandler.PromptCategory {
				result0 := adminsvc.ListPromptCategories(store)
				return projectSlice(result0, func(value admindto.PromptCategory) adminhandler.PromptCategory {
					return adminhandler.PromptCategory(value)
				})
			},
			CreatePromptCategory: func(item adminhandler.PromptCategory) (adminhandler.PromptCategory, error) {
				result0, result1 := adminsvc.CreatePromptCategory(store, admindto.PromptCategory(item))
				return adminhandler.PromptCategory(result0), result1
			},
			DeletePromptCategory: func(category string) error { return adminsvc.DeletePromptCategory(store, category) },
			ListPrompts: func(q kernel.Query) (adminhandler.PromptList, error) {
				result0, result1 := adminsvc.ListPrompts(store, q)
				return toAdminPromptList(result0), result1
			},
			SavePrompt: func(item adminhandler.Prompt) (adminhandler.Prompt, error) {
				result0, result1 := adminsvc.SavePrompt(store, admindto.Prompt(item))
				return adminhandler.Prompt(result0), result1
			},
			DeletePrompt:  func(id string) error { return adminsvc.DeletePrompt(store, id) },
			DeletePrompts: func(ids []string) error { return adminsvc.DeletePrompts(store, ids) },
		},
		AdminCapabilityTemplatesUseCases: adminhandler.AdminCapabilityTemplatesUseCases{
			AdminDefaultCapabilityConfig: func(actor adminhandler.AuthUser, protocol string, capability string, modelKey string) (json.RawMessage, error) {
				result0, result1 := channelsApp.AdminDefaultCapabilityConfig(channelsActorFromAdmin(actor), protocol, capability, modelKey)
				return result0, result1
			},
			AdminListCapabilityTemplates: func(actor adminhandler.AuthUser, capability string) ([]adminhandler.ModelCapabilityTemplate, error) {
				result0, result1 := channelsApp.AdminListCapabilityTemplates(channelsActorFromAdmin(actor), capability)
				return projectSlice(result0, func(value channelsdto.ModelCapabilityTemplate) adminhandler.ModelCapabilityTemplate {
					return toAdminModelCapabilityTemplate(value)
				}), result1
			},
			AdminCreateCapabilityTemplate: func(actor adminhandler.AuthUser, input channelssvc.AdminCapabilityTemplateInput) (adminhandler.ModelCapabilityTemplate, error) {
				result0, result1 := channelsApp.AdminCreateCapabilityTemplate(channelsActorFromAdmin(actor), input)
				return toAdminModelCapabilityTemplate(result0), result1
			},
			AdminRenameCapabilityTemplate: func(actor adminhandler.AuthUser, id string, name string) (adminhandler.ModelCapabilityTemplate, error) {
				result0, result1 := channelsApp.AdminRenameCapabilityTemplate(channelsActorFromAdmin(actor), id, name)
				return toAdminModelCapabilityTemplate(result0), result1
			},
			AdminDeleteCapabilityTemplate: func(actor adminhandler.AuthUser, id string) error {
				result0 := channelsApp.AdminDeleteCapabilityTemplate(channelsActorFromAdmin(actor), id)
				return result0
			},
		},
		AdminChannelModelsUseCases: adminhandler.AdminChannelModelsUseCases{
			GetAdminChannelModelHealth: func(actor adminhandler.AuthUser, channelID string) (*channels.AdminChannelModelHealthReport, error) {
				result0, result1 := channelsApp.GetAdminChannelModelHealth(channelsActorFromAdmin(actor), channelID)
				return result0, result1
			},
			AdminChannelProtocolSuggestion: func(actor adminhandler.AuthUser, channelID string, providerModelKey string, capability string) (*channelssvc.ChannelProtocolSuggestion, error) {
				result0, result1 := channelsApp.AdminChannelProtocolSuggestion(channelsActorFromAdmin(actor), channelID, providerModelKey, capability)
				return result0, result1
			},
			AdminListChannelModelBindableProtocols: func(actor adminhandler.AuthUser, capability string) ([]channelssvc.ChannelModelBindableProtocol, error) {
				result0, result1 := channelsApp.AdminListChannelModelBindableProtocols(channelsActorFromAdmin(actor), capability)
				return result0, result1
			},
			AdminAllChannelModels: func(actor adminhandler.AuthUser, query channelssvc.AdminChannelModelsListQuery) ([]channelssvc.AdminChannelModelListItem, error) {
				result0, result1 := channelsApp.AdminAllChannelModels(channelsActorFromAdmin(actor), query)
				return result0, result1
			},
			AdminGetChannelModel: func(actor adminhandler.AuthUser, id string) (channelssvc.AdminChannelModelDetail, error) {
				result0, result1 := channelsApp.AdminGetChannelModel(channelsActorFromAdmin(actor), id)
				return result0, result1
			},
			AdminCreateChannelModel: func(actor adminhandler.AuthUser, channelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error) {
				result0, result1 := channelsApp.AdminCreateChannelModel(channelsActorFromAdmin(actor), channelID, input)
				return result0, result1
			},
			AdminPatchChannelModel: func(actor adminhandler.AuthUser, channelID string, modelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error) {
				result0, result1 := channelsApp.AdminPatchChannelModel(channelsActorFromAdmin(actor), channelID, modelID, input)
				return result0, result1
			},
			DeleteAdminChannelModels: func(actor adminhandler.AuthUser, channelID string, ids []string) (int64, error) {
				result0, result1 := channelsApp.DeleteAdminChannelModels(channelsActorFromAdmin(actor), channelID, ids, generationApp.ActiveChannelModelTasks)
				return result0, result1
			},
			TestAdminChannelModel: func(ctx context.Context, actor adminhandler.AuthUser, channelID string, input channelssvc.AdminChannelModelSaveInput) (*adminhandler.AdminChannelModelTestResult, error) {
				result0, result1 := channelsApp.TestAdminChannelModel(ctx, channelsActorFromAdmin(actor), channelID, input, generationApp.RunChannelModelProbe)
				return projectPointer(result0, func(value channelsapp.AdminChannelModelTestResult) adminhandler.AdminChannelModelTestResult {
					return adminhandler.AdminChannelModelTestResult{DurationMs: value.DurationMs}
				}), result1
			},
			AdminSetChannelModelEnabled: func(actor adminhandler.AuthUser, id string, enabled bool) (channelssvc.AdminChannelModelDetail, error) {
				result0, result1 := channelsApp.AdminSetChannelModelEnabled(channelsActorFromAdmin(actor), id, enabled)
				return result0, result1
			},
			AdminChannelCatalogStatus: func(actor adminhandler.AuthUser, channelID string) (*channelssvc.ChannelCatalogStatus, error) {
				result0, result1 := channelsApp.AdminChannelCatalogStatus(channelsActorFromAdmin(actor), channelID)
				return result0, result1
			},
			ReadAdminChannelCatalog: func(actor adminhandler.AuthUser, channelID string) (*channelssvc.ChannelCatalogDiff, error) {
				result0, result1 := channelsApp.ReadAdminChannelCatalog(channelsActorFromAdmin(actor), channelID)
				return result0, result1
			},
			ImportAdminChannelModels: func(actor adminhandler.AuthUser, channelID string, selected []string) (*channelssvc.AdminChannelModelImportResult, error) {
				result0, result1 := channelsApp.ImportAdminChannelModels(channelsActorFromAdmin(actor), channelID, selected)
				return result0, result1
			},
			AdminSetChannelRetiredModels: func(actor adminhandler.AuthUser, channelID string, models []string) ([]string, error) {
				result0, result1 := channelsApp.AdminSetChannelRetiredModels(channelsActorFromAdmin(actor), channelID, models)
				return result0, result1
			},
			BatchUpdateAdminAllChannelModels: func(actor adminhandler.AuthUser, updates []channelssvc.BatchChannelModelUpdate) (int, error) {
				result0, result1 := channelsApp.BatchUpdateAdminAllChannelModels(channelsActorFromAdmin(actor), updates)
				return result0, result1
			},
		},
		AdminFinanceUseCases: adminhandler.AdminFinanceUseCases{
			GetCreditPolicy: func() (adminhandler.CreditPolicy, error) {
				result0, result1 := billingsvc.GetCreditPolicy(store)
				return adminhandler.CreditPolicy(result0), result1
			},
			SaveCreditPolicy: func(policy adminhandler.CreditPolicy) (adminhandler.CreditPolicy, error) {
				result0, result1 := billingsvc.SaveCreditPolicy(store, billingdto.CreditPolicy(policy))
				return adminhandler.CreditPolicy(result0), result1
			},
		},
		AdminUsersDetailUseCases: adminhandler.AdminUsersDetailUseCases{
			AdminListUsers: func(actor adminhandler.AuthUser, query kernel.Query, role string, group string) (adminhandler.AdminUserListResponse, error) {
				result, err := usersApp.AdminListUsers(usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, query, role, group)
				if err != nil {
					return adminhandler.AdminUserListResponse{}, err
				}
				items := make([]adminhandler.AdminUserView, 0, len(result.Items))
				for _, item := range result.Items {
					credit := adminCreditAccountFromUsersDTO(item.CreditAccount)
					view := adminUserViewFromUserDTO(item.User, credit)
					view.CreditAccount = &credit
					items = append(items, view)
				}
				return adminhandler.AdminUserListResponse{Items: items, Total: result.Total}, nil
			},
			AdminSaveUser: func(ctx context.Context, actor adminhandler.AuthUser, request adminhandler.AdminUserSaveRequest) (adminhandler.AdminUserView, error) {
				saved, err := authApp.SaveUser(ctx, redisManager, actor.ID, userssvc.AuthAccount{
					ID: request.ID, Username: request.Username, Phone: request.Phone,
					Role: request.Role, Status: request.Status, UserGroup: request.UserGroup,
				}, request.Password)
				if err != nil {
					return adminhandler.AdminUserView{}, err
				}
				account, err := billingsvc.GetOrCreateCreditAccount(store, saved.ID)
				if err != nil {
					return adminhandler.AdminUserView{}, err
				}
				public := billingsvc.ToCreditAccountPublic(account)
				credit := usersdto.AdminCreditAccount{
					AvailableMicrocredits: public.AvailableMicrocredits, ReservedMicrocredits: public.ReservedMicrocredits,
					ImageAvailableMicrocredits: public.ImageAvailableMicrocredits, ImageReservedMicrocredits: public.ImageReservedMicrocredits,
					VideoAvailableMicrocredits: public.VideoAvailableMicrocredits, VideoReservedMicrocredits: public.VideoReservedMicrocredits,
				}
				return adminUserViewFromAuthAccount(saved, credit), nil
			},
			AdminUserDetail: func(actor adminhandler.AuthUser, userID string) (adminhandler.AdminUserDetailView, error) {
				result0, result1 := userDetail.AdminUserDetail(usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, userID)
				return toAdminAdminUserDetailView(result0), result1
			},
			AdminBulkDisableUsers: func(actor adminhandler.AuthUser, ids []string) (adminsvc.AdminBulkDisableResult, error) {
				result, err := usersApp.AdminBulkDisableUsers(usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, ids)
				return adminsvc.AdminBulkDisableResult{Disabled: result.Disabled}, err
			},
			AdminUserLedger: func(actor adminhandler.AuthUser, userID string, query kernel.Query) (adminhandler.AdminUserLedgerList, error) {
				result0, result1 := userDetail.AdminUserLedger(usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, userID, query)
				return toAdminAdminUserLedgerList(result0), result1
			},
			AdminUserTasks: func(actor adminhandler.AuthUser, userID string) (adminsvc.AdminUserTasksView, error) {
				return userDetail.AdminUserTasks(usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, userID)
			},
			AdminUserAuditEvents: func(actor adminhandler.AuthUser, userID string, query kernel.Query) (audit.AdminAuditEventList, error) {
				return userDetail.AdminUserAuditEvents(usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, userID, query)
			},
		},
		AdminUsersExtraUseCases: adminhandler.AdminUsersExtraUseCases{
			AdminAdjustUserPoolCredits: func(actor adminhandler.AuthUser, userID string, pool adminhandler.CreditPool, amountMicro int64, note string) (billingsvc.AdminCreditAdjustResult, error) {
				result0, result1 := billingsvc.AdminAdjustUserPoolCredits(store, billing.LookupUserID, usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, userID, billingdto.CreditPool(pool), amountMicro, note)
				return result0, result1
			},
			AdminSetUserGroup: func(actor adminhandler.AuthUser, userID string, groupCode string) (userssvc.AdminSetUserGroupResult, error) {
				result0, result1 := usersApp.AdminSetUserGroup(usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, userID, groupCode)
				return result0, result1
			},
		},
		LogsUseCases: adminhandler.LogsUseCases{
			AdminAPICallLogs: func(actor adminhandler.AuthUser, query adminhandler.APICallLogQuery) (*logssvc.APICallLogPage, error) {
				return logsApp.AdminAPICallLogs(logsActor(actor), fromAdminAPICallLogQuery(query))
			},
			AdminAPICallLog: func(actor adminhandler.AuthUser, id string) (*adminhandler.ApiCallLog, error) {
				result0, result1 := logsApp.AdminAPICallLog(logsActor(actor), id)
				return projectPointer(result0, func(value logsdto.APICallLogView) adminhandler.ApiCallLog { return toAdminApiCallLog(value) }), result1
			},
			AdminAPICallLogMediaResource: func(actor adminhandler.AuthUser, logID string) (*storagedto.Resource, error) {
				return logsApp.AdminAPICallLogMediaResource(logsActor(actor), logID)
			},
			PrepareAdminAPICallLogReferenceDelivery: func(actor adminhandler.AuthUser, logID string, referenceID string) (*storagedto.Resource, error) {
				return logsApp.PrepareAdminAPICallLogReferenceDelivery(logsActor(actor), logID, referenceID)
			},
			AdminAPICallLogsCSV: func(actor adminhandler.AuthUser, query adminhandler.APICallLogQuery) ([]byte, error) {
				return logsApp.AdminAPICallLogsCSV(logsActor(actor), fromAdminAPICallLogQuery(query))
			},
			AdminDeleteAPICallLogs: func(actor adminhandler.AuthUser, days int) (int, error) {
				return logsApp.AdminDeleteAPICallLogs(logsActor(actor), days)
			},
			AdminQueryFailedVideoTask: func(ctx context.Context, actor adminhandler.AuthUser, logID string, requestedProviderID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error) {
				return generationApp.AdminQueryFailedVideoTask(ctx, generationActorFromAdmin(actor), logID, requestedProviderID, charge)
			},
			AdminRecoverVideoByURL: func(ctx context.Context, actor adminhandler.AuthUser, logID string, rawURL string, providerRequestID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error) {
				return generationApp.AdminRecoverVideoByURL(ctx, generationActorFromAdmin(actor), logID, rawURL, providerRequestID, charge)
			},
			AdminRecoverTaskMedia: func(actor adminhandler.AuthUser, logID string, refundedBilling string) (*generationdto.Task, error) {
				return generationApp.AdminRecoverTaskMedia(generationActorFromAdmin(actor), logID, refundedBilling)
			},
			TaskSummaryForOutput: generationApp.TaskSummaryForOutput,
			AdminBatchQueryFailedVideoTasks: func(ctx context.Context, actor adminhandler.AuthUser, logIDs []string) (*generationsvc.ProviderTaskRecoveryBatchResult, error) {
				return generationApp.AdminBatchQueryFailedVideoTasks(ctx, generationActorFromAdmin(actor), logIDs)
			},
			ListAdminSmsLogs: func(q kernel.Query) ([]authdto.SmsSendRecord, int64, error) {
				return authsvc.ListAdminSmsLogs(store, q)
			},
			AdminSmsStats: func(day string) (authdto.SmsSendStats, error) {
				return authsvc.AdminSmsStats(store, day)
			},
			ListAdminLoginLogs: func(q kernel.Query) ([]authdto.LoginLog, int64, error) {
				return authsvc.ListAdminLoginLogs(store, q)
			},
			ListAdminRiskEvents: func(q kernel.Query) ([]authdto.RiskEvent, int64, error) {
				return authsvc.ListAdminRiskEvents(store, q)
			},
		},
	}
}

func generationActorFromAdmin(actor adminhandler.AuthUser) generationapp.Actor {
	return actor.Actor()
}

func channelsActorFromAdmin(actor adminhandler.AuthUser) channelsapp.Actor {
	return actor.Actor()
}

func toAdminPromptList(v admindto.PromptList) adminhandler.PromptList {
	return adminhandler.PromptList{
		Items: projectSlice(v.Items, func(value admindto.Prompt) adminhandler.Prompt { return adminhandler.Prompt(value) }),
		Tags:  v.Tags,
		Categories: projectSlice(v.Categories, func(value admindto.PromptCategory) adminhandler.PromptCategory {
			return adminhandler.PromptCategory(value)
		}),
		Total: v.Total,
	}
}

func toAdminModelCapabilityTemplate(v channelsdto.ModelCapabilityTemplate) adminhandler.ModelCapabilityTemplate {
	return adminhandler.ModelCapabilityTemplate{
		ID:                   v.ID,
		Name:                 v.Name,
		Capability:           v.Capability,
		CapabilityConfigJSON: v.CapabilityConfigJSON,
		CapabilityConfig:     v.CapabilityConfig,
		CreatedBy:            v.CreatedBy,
		CreatedAt:            v.CreatedAt,
		UpdatedAt:            v.UpdatedAt,
		DeletedAt:            sql.NullTime(v.DeletedAt),
	}
}

func adminCreditAccountFromDetail(v adminsvc.AdminUserCreditAccount) adminhandler.CreditAccountPublic {
	return adminhandler.CreditAccountPublic(v)
}

func adminCreditAccountFromUsersDTO(v usersdto.AdminCreditAccount) adminhandler.CreditAccountPublic {
	return adminhandler.CreditAccountPublic{
		AvailableMicrocredits: v.AvailableMicrocredits, ReservedMicrocredits: v.ReservedMicrocredits,
		ImageAvailableMicrocredits: v.ImageAvailableMicrocredits, ImageReservedMicrocredits: v.ImageReservedMicrocredits,
		VideoAvailableMicrocredits: v.VideoAvailableMicrocredits, VideoReservedMicrocredits: v.VideoReservedMicrocredits,
	}
}

func adminUserViewFromUserDTO(v usersdto.User, credit adminhandler.CreditAccountPublic) adminhandler.AdminUserView {
	return adminhandler.AdminUserView{
		ID: v.ID, Username: v.Username, Phone: v.Phone, AvatarURL: v.AvatarURL,
		Role: string(v.Role), UserGroup: v.UserGroup, MembershipUntil: v.MembershipUntil, WechatID: v.WechatID,
		Status: string(v.Status), LastLoginAt: v.LastLoginAt, PasswordUpdatedAt: v.PasswordUpdatedAt,
		Extra: v.Extra, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		Credits: float64(credit.AvailableMicrocredits) / 1_000_000,
	}
}

func adminUserViewFromRecord(v adminsvc.AdminUserRecord, credit adminsvc.AdminUserCreditAccount) adminhandler.AdminUserView {
	return adminhandler.AdminUserView{
		ID: v.ID, Username: v.Username, Phone: v.Phone, AvatarURL: v.AvatarURL,
		Role: v.Role, UserGroup: v.UserGroup, MembershipUntil: v.MembershipUntil, WechatID: v.WechatID,
		Status: v.Status, LastLoginAt: v.LastLoginAt, PasswordUpdatedAt: v.PasswordUpdatedAt,
		Extra: v.Extra, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		Credits: float64(credit.AvailableMicrocredits) / 1_000_000,
	}
}

func adminUserViewFromAuthAccount(v userssvc.AuthAccount, credit usersdto.AdminCreditAccount) adminhandler.AdminUserView {
	return adminhandler.AdminUserView{
		ID: v.ID, Username: v.Username, Phone: v.Phone, AvatarURL: v.AvatarURL,
		Role: v.Role, UserGroup: v.UserGroup, MembershipUntil: v.MembershipUntil, WechatID: v.WechatID,
		Status: v.Status, LastLoginAt: v.LastLoginAt, PasswordUpdatedAt: v.PasswordUpdatedAt,
		Extra: v.Extra, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		Credits: float64(credit.AvailableMicrocredits) / 1_000_000,
	}
}

func toAdminAdminUserDetailView(v adminsvc.AdminUserDetailView) adminhandler.AdminUserDetailView {
	return adminhandler.AdminUserDetailView{
		User:           adminUserViewFromRecord(v.User, v.CreditAccount),
		CreditAccount:  adminCreditAccountFromDetail(v.CreditAccount),
		UserGroup:      adminhandler.PublicUserGroup(v.UserGroup),
		Storage:        toAdminStorageUsagePointer(v.Storage),
		StorageMetrics: toAdminStorageMetrics(v.StorageMetrics),
		Counts:         v.Counts,
		Errors:         v.Errors,
	}
}

func toAdminStorageUsagePointer(v *adminsvc.AdminUserStorageUsage) *storageMod.AccountFileStorageUsage {
	if v == nil {
		return nil
	}
	return &storageMod.AccountFileStorageUsage{
		UsedBytes: v.UsedBytes, BaseBytes: v.BaseBytes, GrantedBytes: v.GrantedBytes, TotalBytes: v.TotalBytes,
		Unlimited: v.Unlimited, OverLimit: v.OverLimit, OverLimitSince: v.OverLimitSince,
		ReadOnlyAt: v.ReadOnlyAt, ReadOnly: v.ReadOnly, NextExpiresAt: v.NextExpiresAt,
	}
}

func toAdminStorageMetrics(v adminsvc.AdminUserStorageMetrics) storagesvc.UserStorageMetrics {
	return storagesvc.UserStorageMetrics{
		File: storagesvc.UserStorageMetricsFile{
			Label: v.File.Label, Used: v.File.Used, Limit: v.File.Limit, Unlimited: v.File.Unlimited,
			Base: v.File.Base, Granted: v.File.Granted, OverLimit: v.File.OverLimit, ReadOnly: v.File.ReadOnly,
			OverLimitSince: v.File.OverLimitSince, ReadOnlyAt: v.File.ReadOnlyAt, NextExpiresAt: v.File.NextExpiresAt,
		},
		Daily: storagesvc.UserStorageMetricsDaily{Label: v.Daily.Label, Used: v.Daily.Used, Limit: v.Daily.Limit},
		Structured: storagesvc.UserStorageMetricsStructured{
			Label: v.Structured.Label, Used: v.Structured.Used, Limit: v.Structured.Limit,
			CanvasCount: v.Structured.CanvasCount, CanvasLimit: v.Structured.CanvasLimit,
			AssetCount: v.Structured.AssetCount, AssetLimit: v.Structured.AssetLimit,
		},
		Task: storagesvc.UserStorageMetricsTask{
			Label: v.Task.Label, Bytes: v.Task.Bytes, BytesLimit: v.Task.BytesLimit,
			Count: v.Task.Count, CountLimit: v.Task.CountLimit,
		},
	}
}

func toAdminAdminUserLedgerList(v adminsvc.AdminUserLedgerList) adminhandler.AdminUserLedgerList {
	return adminhandler.AdminUserLedgerList{
		Items: projectSlice(v.Items, toAdminLedgerEntryFromDTO),
		Total: v.Total,
	}
}

func toAdminLedgerEntryFromDTO(v adminsvc.AdminLedgerEntry) adminhandler.CreditLedgerEntry {
	return adminhandler.CreditLedgerEntry{
		ID: v.ID, AccountID: v.AccountID, UserID: v.UserID, TeamID: v.TeamID, MembershipID: v.MembershipID,
		TransferID: v.TransferID, Type: adminhandler.CreditLedgerType(v.Type), AmountMicrocredits: v.AmountMicrocredits,
		AvailableDeltaMicrocredits: v.AvailableDeltaMicrocredits, ReservedDeltaMicrocredits: v.ReservedDeltaMicrocredits,
		AvailableAfterMicrocredits: v.AvailableAfterMicrocredits, ReservedAfterMicrocredits: v.ReservedAfterMicrocredits,
		BillingOrderID: v.BillingOrderID, PaymentOrderID: v.PaymentOrderID, RedeemCodeID: v.RedeemCodeID,
		ActorUserID: v.ActorUserID, Model: v.Model, ChannelID: v.ChannelID, Scene: v.Scene, Pool: v.Pool,
		ReferenceKey: v.ReferenceKey, Note: v.Note, CreatedAt: v.CreatedAt, Amount: v.Amount, Balance: v.Balance,
		BalanceMicrocredits: v.BalanceMicrocredits, UserDisplayName: v.UserDisplayName, BillingStatus: v.BillingStatus,
		ReservedMicrocredits: v.ReservedMicrocredits, ChargedMicrocredits: v.ChargedMicrocredits,
		RefundedMicrocredits: v.RefundedMicrocredits,
	}
}

func logsActor(actor adminhandler.AuthUser) logsapp.Actor {
	return logsapp.Actor{ID: actor.ID, Role: string(actor.Role)}
}

func fromAdminAPICallLogQuery(v adminhandler.APICallLogQuery) logsapp.APICallLogQuery {
	return logsapp.APICallLogQuery{
		AnalyticsQuery: logsapp.AnalyticsQuery{
			From: v.AnalyticsQuery.From, To: v.AnalyticsQuery.To, TZ: v.AnalyticsQuery.TZ,
			UserID: v.AnalyticsQuery.UserID, Model: v.AnalyticsQuery.Model,
			ChannelID: v.AnalyticsQuery.ChannelID, Capability: v.AnalyticsQuery.Capability,
		},
		RecordType: v.RecordType,
		Keyword:    v.Keyword,
		Status:     v.Status,
		IDs:        v.IDs,
		Page:       v.Page,
		PageSize:   v.PageSize,
	}
}

func toAdminApiCallLog(v logsdto.APICallLogView) adminhandler.ApiCallLog {
	return adminhandler.ApiCallLog{
		APICallProtocol:        adminhandler.APICallProtocol(v.APICallProtocol),
		ID:                     v.ID,
		UserID:                 v.UserID,
		TraceID:                v.TraceID,
		RequestID:              v.RequestID,
		UserDisplayName:        v.UserDisplayName,
		UserAccount:            v.UserAccount,
		ChannelID:              v.ChannelID,
		ChannelName:            v.ChannelName,
		TaskID:                 v.TaskID,
		TaskStatus:             v.TaskStatus,
		MediaStage:             v.MediaStage,
		BillingOrderID:         v.BillingOrderID,
		BillingStatus:          v.BillingStatus,
		BillingReservedAmount:  v.BillingReservedAmount,
		BillingSettledAmount:   v.BillingSettledAmount,
		BillingAvailable:       v.BillingAvailable,
		CreditCostConfigured:   v.CreditCostConfigured,
		CreditCostMicrocredits: v.CreditCostMicrocredits,
		Source:                 v.Source,
		Capability:             v.Capability,
		Operation:              v.Operation,
		RequestKind:            v.RequestKind,
		Billable:               v.Billable,
		APIFormat:              v.APIFormat,
		Method:                 v.Method,
		Path:                   v.Path,
		Model:                  v.Model,
		Status:                 adminhandler.ApiCallStatus(v.Status),
		StatusCode:             v.StatusCode,
		DurationMs:             v.DurationMs,
		PollCount:              v.PollCount,
		ProviderStatus:         v.ProviderStatus,
		InputTokens:            v.InputTokens,
		OutputTokens:           v.OutputTokens,
		CachedTokens:           v.CachedTokens,
		CacheWriteTokens:       v.CacheWriteTokens,
		UsageAvailable:         v.UsageAvailable,
		MediaCount:             v.MediaCount,
		MediaPreviewURL:        v.MediaPreviewURL,
		MediaPreviewKind:       v.MediaPreviewKind,
		MediaWidth:             v.MediaWidth,
		MediaHeight:            v.MediaHeight,
		VideoSeconds:           v.VideoSeconds,
		ProviderRequestID:      v.ProviderRequestID,
		RouteRun:               v.RouteRun,
		EstimatedCostMicros:    v.EstimatedCostMicros,
		CostAvailable:          v.CostAvailable,
		Currency:               v.Currency,
		ErrorCode:              v.ErrorCode,
		Error:                  v.Error,
		ConcurrencyLimit:       v.ConcurrencyLimit,
		UpstreamURL:            v.UpstreamURL,
		RequestContentType:     v.RequestContentType,
		RequestBody:            v.RequestBody,
		ResponseBody:           v.ResponseBody,
		GenerationContentJSON:  v.GenerationContentJSON,
		GenerationContent: projectPointer(v.GenerationContent, func(value logsdto.APICallGenerationContent) adminhandler.APICallGenerationContent {
			return toAdminAPICallGenerationContent(value)
		}),
		StartedAt:      v.StartedAt,
		CreatedAt:      v.CreatedAt,
		CreatedAtEpoch: v.CreatedAtEpoch,
		StorageBytes:   v.StorageBytes,
	}
}

func toAdminAPICallGenerationContent(v logsdto.APICallGenerationContent) adminhandler.APICallGenerationContent {
	return adminhandler.APICallGenerationContent{
		Prompt: v.Prompt,
		References: projectSlice(v.References, func(value logsdto.APICallGenerationReference) adminhandler.APICallGenerationReference {
			return adminhandler.APICallGenerationReference(value)
		}),
		Source:     v.Source,
		Incomplete: v.Incomplete,
		Note:       v.Note,
	}
}
