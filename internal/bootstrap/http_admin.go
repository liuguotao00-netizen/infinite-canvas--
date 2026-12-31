package bootstrap

import (
	"context"
	"encoding/json"

	gorm "gorm.io/gorm"

	adminapp "mfncanvas/internal/modules/admin/application"
	admindto "mfncanvas/internal/modules/admin/dto"
	adminhandler "mfncanvas/internal/modules/admin/handler"
	adminsvc "mfncanvas/internal/modules/admin/service"
	authapp "mfncanvas/internal/modules/auth/application"
	authdto "mfncanvas/internal/modules/auth/dto"
	authsvc "mfncanvas/internal/modules/auth/service"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storagehandler "mfncanvas/internal/modules/storage/handler"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/shared/userprincipal"
)

type promptSyncKVAdapter struct{}

func (promptSyncKVAdapter) GetSettingByKey(db *gorm.DB, key string) (json.RawMessage, bool, error) {
	policy, ok, err := settingssvc.ReadPolicy(db, key)
	if err != nil || !ok {
		return nil, ok, err
	}
	return policy.Value, true, nil
}

func (promptSyncKVAdapter) SaveSettingByKey(db *gorm.DB, key string, value json.RawMessage, updatedAt string) error {
	return settingssvc.WritePolicy(db, key, value, updatedAt)
}

func bindAdminHTTP(store *gorm.DB, billing billingBindings, usersApp usersapp.Service, authApp authapp.Service, redisManager *platformredis.Manager, adminAPILogs adminapp.APILogs, generationApp generationapp.Service, storageHTTP storagehandler.Endpoints, channelsApp channelsapp.Service, userDetail adminsvc.UserDetailAggregator, promptSync *adminsvc.PromptSyncManager) adminhandler.Endpoints {
	return adminhandler.Endpoints{
		WriteResourceFile: storageHTTP.WriteResourceFile,
		UserFromContext:   userssvc.UserFromContext,
		AdminUseCases: adminhandler.AdminUseCases{
			ListPromptCategories: func() []admindto.PromptCategory { return adminsvc.ListPromptCategories(store) },
			CreatePromptCategory: func(actorID string, item admindto.PromptCategory) (admindto.PromptCategory, error) {
				return adminsvc.CreatePromptCategory(store, actorID, item)
			},
			DeletePromptCategory: func(actorID, category string) error { return adminsvc.DeletePromptCategory(store, actorID, category) },
			ListPrompts: func(ctx context.Context, q kernel.Query) (admindto.PromptList, error) {
				return adminsvc.ListPrompts(ctx, store, q)
			},
			SavePrompt: func(actorID string, item admindto.Prompt) (admindto.Prompt, error) {
				return adminsvc.SavePrompt(store, actorID, item)
			},
			DeletePrompt:         func(actorID, id string) error { return adminsvc.DeletePrompt(store, actorID, id) },
			DeletePrompts:        func(actorID string, ids []string) error { return adminsvc.DeletePrompts(store, actorID, ids) },
			GetPromptSyncStatus:  promptSync.GetStatus,
			SavePromptSyncConfig: promptSync.SaveConfig,
			SyncPromptsNow:       promptSync.SyncNow,
			ListAdminAuditEvents: func(ctx context.Context, query audit.ListQuery) (audit.AdminAuditEventList, error) {
				return adminsvc.ListAdminAuditEvents(ctx, store, query)
			},
		},
		AdminCapabilityTemplatesUseCases: adminhandler.AdminCapabilityTemplatesUseCases{
			AdminDefaultCapabilityConfig:  channelsApp.AdminDefaultCapabilityConfig,
			AdminListCapabilityTemplates:  channelsApp.AdminListCapabilityTemplates,
			AdminCreateCapabilityTemplate: channelsApp.AdminCreateCapabilityTemplate,
			AdminRenameCapabilityTemplate: channelsApp.AdminRenameCapabilityTemplate,
			AdminDeleteCapabilityTemplate: channelsApp.AdminDeleteCapabilityTemplate,
		},
		AdminChannelModelsUseCases: adminhandler.AdminChannelModelsUseCases{
			AdminListChannels:                      channelsApp.AdminListChannels,
			AdminCreateChannel:                     channelsApp.AdminCreateChannel,
			AdminUpdateChannel:                     channelsApp.AdminUpdateChannel,
			AdminDeleteChannel:                     channelsApp.AdminDeleteChannel,
			AdminDuplicateChannel:                  channelsApp.AdminDuplicateChannel,
			AdminExportChannels:                    channelsApp.AdminExportChannels,
			AdminImportChannels:                    channelsApp.AdminImportChannels,
			AdminModelGroupOrder:                   channelsApp.AdminModelGroupOrder,
			SaveAdminModelGroupOrder:               channelsApp.SaveAdminModelGroupOrder,
			SaveAdminDisplayGroupOrder:             channelsApp.SaveAdminDisplayGroupOrder,
			GetAdminChannelModelHealth:             channelsApp.GetAdminChannelModelHealth,
			AdminChannelProtocolSuggestion:         channelsApp.AdminChannelProtocolSuggestion,
			AdminListChannelModelBindableProtocols: channelsApp.AdminListChannelModelBindableProtocols,
			AdminAllChannelModels:                  channelsApp.AdminAllChannelModels,
			AdminGetChannelModel:                   channelsApp.AdminGetChannelModel,
			AdminCreateChannelModel:                channelsApp.AdminCreateChannelModel,
			AdminPatchChannelModel:                 channelsApp.AdminPatchChannelModel,
			DeleteAdminChannelModels: func(actor userprincipal.Actor, channelID string, ids []string) (int64, error) {
				return channelsApp.DeleteAdminChannelModels(actor, channelID, ids, generationApp.ActiveChannelModelTasks)
			},
			TestAdminChannelModel: func(ctx context.Context, actor userprincipal.Actor, channelID string, input channelssvc.AdminChannelModelSaveInput) (*channelsapp.AdminChannelModelTestResult, error) {
				return channelsApp.TestAdminChannelModel(ctx, actor, channelID, input, generationApp.RunChannelModelProbe)
			},
			AdminSetChannelModelEnabled:      channelsApp.AdminSetChannelModelEnabled,
			AdminChannelCatalogStatus:        channelsApp.AdminChannelCatalogStatus,
			ReadAdminChannelCatalog:          channelsApp.ReadAdminChannelCatalog,
			ImportAdminChannelModels:         channelsApp.ImportAdminChannelModels,
			BatchUpdateAdminAllChannelModels: channelsApp.BatchUpdateAdminAllChannelModels,
		},
		AdminFinanceUseCases: adminhandler.AdminFinanceUseCases{
			GetCreditPolicy: func() (billingdto.CreditPolicy, error) { return billingsvc.GetCreditPolicy(store) },
			SaveCreditPolicy: func(actorID string, policy billingdto.CreditPolicy) (billingdto.CreditPolicy, error) {
				return billingsvc.SaveCreditPolicy(store, actorID, policy)
			},
		},
		AdminUsersDetailUseCases: adminhandler.AdminUsersDetailUseCases{
			AdminListUsers: func(actor userprincipal.Actor, query kernel.Query, role string, group string) (adminhandler.AdminUserListResponse, error) {
				result, err := usersApp.AdminListUsers(actor, query, role, group)
				if err != nil {
					return adminhandler.AdminUserListResponse{}, err
				}
				items := make([]adminhandler.AdminUserView, 0, len(result.Items))
				for _, item := range result.Items {
					credit := billingdto.CreditAccountPublic{
						AvailableMicrocredits:      item.CreditAccount.AvailableMicrocredits,
						ReservedMicrocredits:       item.CreditAccount.ReservedMicrocredits,
						ImageAvailableMicrocredits: item.CreditAccount.ImageAvailableMicrocredits,
						ImageReservedMicrocredits:  item.CreditAccount.ImageReservedMicrocredits,
						VideoAvailableMicrocredits: item.CreditAccount.VideoAvailableMicrocredits,
						VideoReservedMicrocredits:  item.CreditAccount.VideoReservedMicrocredits,
					}
					view := adminUserViewFromAccount(userssvc.AuthAccountFromModel(item.User), &credit)
					items = append(items, view)
				}
				return adminhandler.AdminUserListResponse{Items: items, Total: result.Total}, nil
			},
			AdminSaveUser: func(ctx context.Context, actor userprincipal.Actor, request adminhandler.AdminUserSaveRequest) (adminhandler.AdminUserView, error) {
				saved, err := authApp.SaveUser(ctx, redisManager, actor.ID, userssvc.AuthAccount{
					ID: request.ID, Username: request.Username, DisplayName: request.DisplayName, Phone: request.Phone,
					Role: request.Role, Status: request.Status, UserGroup: request.UserGroup,
				}, request.Password)
				if err != nil {
					return adminhandler.AdminUserView{}, err
				}
				account, err := billingsvc.GetOrCreateCreditAccount(store, saved.ID)
				if err != nil {
					return adminhandler.AdminUserView{}, err
				}
				credit := billingsvc.ToCreditAccountPublic(account)
				return adminUserViewFromAccount(saved, &credit), nil
			},
			AdminUserDetail: userDetail.AdminUserDetail,
			AdminBulkDisableUsers: func(ctx context.Context, actor userprincipal.Actor, ids []string) (adminsvc.AdminBulkDisableResult, error) {
				result, err := usersApp.AdminBulkDisableUsers(ctx, actor, ids)
				return adminsvc.AdminBulkDisableResult{Disabled: result.Disabled}, err
			},
			AdminUserLedger:      userDetail.AdminUserLedger,
			AdminUserTasks:       userDetail.AdminUserTasks,
			AdminUserAuditEvents: userDetail.AdminUserAuditEvents,
		},
		AdminUsersExtraUseCases: adminhandler.AdminUsersExtraUseCases{
			AdminAdjustUserPoolCredits: func(actor userprincipal.Actor, userID string, pool billingdto.CreditPool, amountMicro int64, note string, idempotencyKey ...string) (billingsvc.AdminCreditAdjustResult, error) {
				return billingsvc.AdminAdjustUserPoolCredits(store, billing.LookupUserID, actor, userID, pool, amountMicro, note, idempotencyKey...)
			},
			AdminSetUserGroup: usersApp.AdminSetUserGroup,
		},
		LogsUseCases: adminhandler.LogsUseCases{
			AdminAPICallLogs:                        adminAPILogs.AdminAPICallLogs,
			AdminAPICallLog:                         adminAPILogs.AdminAPICallLog,
			AdminAPICallLogMediaResource:            adminAPILogs.AdminAPICallLogMediaResource,
			PrepareAdminAPICallLogReferenceDelivery: adminAPILogs.PrepareAdminAPICallLogReferenceDelivery,
			AdminAPICallLogsCSV:                     adminAPILogs.AdminAPICallLogsCSV,
			AdminDeleteAPICallLogs:                  adminAPILogs.AdminDeleteAPICallLogs,
			AdminQueryFailedVideoTask:               generationApp.AdminQueryFailedVideoTask,
			AdminRecoverVideoByURL:                  generationApp.AdminRecoverVideoByURL,
			AdminRecoverTaskMedia:                   generationApp.AdminRecoverTaskMedia,
			TaskSummaryForOutput:                    generationApp.TaskSummaryForOutput,
			AdminBatchQueryFailedVideoTasks:         generationApp.AdminBatchQueryFailedVideoTasks,
			ListAdminSmsLogs: func(ctx context.Context, q kernel.Query) ([]authdto.SmsSendRecord, int64, error) {
				return authsvc.ListAdminSmsLogs(store.WithContext(ctx), q)
			},
			AdminSmsStats: func(day string) (authdto.SmsSendStats, error) { return authsvc.AdminSmsStats(store, day) },
			AdminSmsStatsContext: func(ctx context.Context, day string) (authdto.SmsSendStats, error) {
				return authsvc.AdminSmsStatsContext(ctx, store, day)
			},
			ListAdminLoginLogs: func(ctx context.Context, q kernel.Query) ([]authdto.LoginLog, int64, error) {
				return authsvc.ListAdminLoginLogs(store.WithContext(ctx), q)
			},
			ListAdminRiskEvents: func(ctx context.Context, q kernel.Query) ([]authdto.RiskEvent, int64, error) {
				return authsvc.ListAdminRiskEvents(store.WithContext(ctx), q)
			},
		},
	}
}

// adminUserViewFromAccount 是管理端用户视图（列表、保存与详情）的唯一映射函数，统一透传 DisplayName 与算力投影。
func adminUserViewFromAccount(v userssvc.AuthAccount, credit *billingdto.CreditAccountPublic) adminsvc.AdminUserView {
	view := adminsvc.AdminUserView{
		ID: v.ID, Username: v.Username, DisplayName: v.DisplayName, Phone: v.Phone, AvatarURL: v.AvatarURL,
		Role: v.Role, UserGroup: v.UserGroup, MembershipUntil: v.MembershipUntil, WechatID: v.WechatID,
		Status: v.Status, LastLoginAt: v.LastLoginAt, PasswordUpdatedAt: v.PasswordUpdatedAt,
		Extra: v.Extra, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if credit != nil {
		view.Credits = float64(credit.AvailableMicrocredits) / 1_000_000
		view.CreditAccount = credit
	}
	return view
}
