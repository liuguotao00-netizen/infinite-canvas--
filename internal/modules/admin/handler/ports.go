package admin

import (
	context "context"
	json "encoding/json"
	adminapp "mfncanvas/internal/modules/admin/application"
	admindto "mfncanvas/internal/modules/admin/dto"
	adminsvc "mfncanvas/internal/modules/admin/service"
	authdto "mfncanvas/internal/modules/auth/dto"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channels "mfncanvas/internal/modules/channels"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"
	http "net/http"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	WriteResourceFile                func(http.ResponseWriter, *http.Request, storagedto.Resource, string)
	UserFromContext                  func(ctx context.Context) (AuthUser, bool)
	AdminUseCases                    AdminUseCases
	AdminCapabilityTemplatesUseCases AdminCapabilityTemplatesUseCases
	AdminChannelModelsUseCases       AdminChannelModelsUseCases
	AdminFinanceUseCases             AdminFinanceUseCases
	AdminUsersDetailUseCases         AdminUsersDetailUseCases
	AdminUsersExtraUseCases          AdminUsersExtraUseCases
	LogsUseCases                     LogsUseCases
}

type AdminUseCases struct {
	ListPromptCategories func() []admindto.PromptCategory
	CreatePromptCategory func(actorID string, item admindto.PromptCategory) (admindto.PromptCategory, error)
	DeletePromptCategory func(actorID, category string) error
	ListPrompts          func(ctx context.Context, q kernel.Query) (admindto.PromptList, error)
	SavePrompt           func(actorID string, item admindto.Prompt) (admindto.Prompt, error)
	DeletePrompt         func(actorID, id string) error
	DeletePrompts        func(actorID string, ids []string) error
	GetPromptSyncStatus  func() (admindto.PromptSyncStatus, error)
	SavePromptSyncConfig func(actorID string, cfg admindto.PromptSyncConfig) (admindto.PromptSyncStatus, error)
	SyncPromptsNow       func(ctx context.Context, actorID string) (admindto.PromptSyncStatus, error)
	ListAdminAuditEvents func(ctx context.Context, query audit.ListQuery) (audit.AdminAuditEventList, error)
}

type AdminCapabilityTemplatesUseCases struct {
	AdminDefaultCapabilityConfig  func(actor userprincipal.Actor, protocol string, capability string, modelKey string) (json.RawMessage, error)
	AdminListCapabilityTemplates  func(actor userprincipal.Actor, capability string) ([]channelsdto.ModelCapabilityTemplate, error)
	AdminCreateCapabilityTemplate func(actor userprincipal.Actor, input channelssvc.AdminCapabilityTemplateInput) (channelsdto.ModelCapabilityTemplate, error)
	AdminRenameCapabilityTemplate func(actor userprincipal.Actor, id string, name string) (channelsdto.ModelCapabilityTemplate, error)
	AdminDeleteCapabilityTemplate func(actor userprincipal.Actor, id string) error
}

type AdminChannelModelsUseCases struct {
	AdminListChannels                      func(actor userprincipal.Actor) ([]channelssvc.AdminChannelView, error)
	AdminCreateChannel                     func(actor userprincipal.Actor, input channelssvc.AdminChannelCreateInput) (channelssvc.AdminChannelView, error)
	AdminUpdateChannel                     func(actor userprincipal.Actor, id string, input channelssvc.AdminChannelUpdateInput) (channelssvc.AdminChannelView, error)
	AdminDeleteChannel                     func(actor userprincipal.Actor, id string) error
	AdminDuplicateChannel                  func(actor userprincipal.Actor, id string) (channelssvc.AdminChannelView, error)
	AdminExportChannels                    func(actor userprincipal.Actor, ids []string) (*channelssvc.AdminChannelExportPayload, error)
	AdminImportChannels                    func(actor userprincipal.Actor, payload channelssvc.AdminChannelExportPayload) (*channelssvc.AdminChannelImportResult, error)
	AdminModelGroupOrder                   func(actor userprincipal.Actor) (channelssvc.ModelGroupOrderConfig, error)
	SaveAdminModelGroupOrder               func(actor userprincipal.Actor, order []string) (channelssvc.ModelGroupOrderConfig, error)
	SaveAdminDisplayGroupOrder             func(actor userprincipal.Actor, order []string) (channelssvc.ModelGroupOrderConfig, error)
	GetAdminChannelModelHealth             func(actor userprincipal.Actor, channelID string) (*channels.AdminChannelModelHealthReport, error)
	AdminChannelProtocolSuggestion         func(actor userprincipal.Actor, channelID string, providerModelKey string, capability string) (*channelssvc.ChannelProtocolSuggestion, error)
	AdminListChannelModelBindableProtocols func(actor userprincipal.Actor, capability string) ([]channelssvc.ChannelModelBindableProtocol, error)
	AdminAllChannelModels                  func(actor userprincipal.Actor, query channelssvc.AdminChannelModelsListQuery) ([]channelssvc.AdminChannelModelListItem, error)
	AdminGetChannelModel                   func(actor userprincipal.Actor, id string) (channelssvc.AdminChannelModelDetail, error)
	AdminCreateChannelModel                func(actor userprincipal.Actor, channelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error)
	AdminPatchChannelModel                 func(actor userprincipal.Actor, channelID string, modelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error)
	DeleteAdminChannelModels               func(actor userprincipal.Actor, channelID string, ids []string) (int64, error)
	TestAdminChannelModel                  func(ctx context.Context, actor userprincipal.Actor, channelID string, input channelssvc.AdminChannelModelSaveInput) (*channelsapp.AdminChannelModelTestResult, error)
	AdminSetChannelModelEnabled            func(actor userprincipal.Actor, id string, enabled bool) (channelssvc.AdminChannelModelDetail, error)
	AdminChannelCatalogStatus              func(actor userprincipal.Actor, channelID string) (*channelssvc.ChannelCatalogStatus, error)
	ReadAdminChannelCatalog                func(actor userprincipal.Actor, channelID string) (*channelssvc.ChannelCatalogDiff, error)
	ImportAdminChannelModels               func(actor userprincipal.Actor, channelID string, selected []string) (*channelssvc.AdminChannelModelImportResult, error)
	BatchUpdateAdminAllChannelModels       func(actor userprincipal.Actor, updates []channelssvc.BatchChannelModelUpdate) (int, error)
}

type AdminFinanceUseCases struct {
	GetCreditPolicy  func() (billingdto.CreditPolicy, error)
	SaveCreditPolicy func(actorID string, policy billingdto.CreditPolicy) (billingdto.CreditPolicy, error)
}

type AdminUsersDetailUseCases struct {
	AdminListUsers        func(actor userprincipal.Actor, query kernel.Query, role string, group string) (AdminUserListResponse, error)
	AdminSaveUser         func(ctx context.Context, actor userprincipal.Actor, request AdminUserSaveRequest) (AdminUserView, error)
	AdminUserDetail       func(ctx context.Context, actor userprincipal.Actor, userID string) (AdminUserDetailView, error)
	AdminBulkDisableUsers func(ctx context.Context, actor userprincipal.Actor, ids []string) (adminsvc.AdminBulkDisableResult, error)
	AdminUserLedger       func(actor userprincipal.Actor, userID string, query kernel.Query) (adminsvc.AdminUserLedgerList, error)
	AdminUserTasks        func(actor userprincipal.Actor, userID string) (adminsvc.AdminUserTasksView, error)
	AdminUserAuditEvents  func(ctx context.Context, actor userprincipal.Actor, userID string, query kernel.Query) (audit.AdminAuditEventList, error)
}

type AdminUsersExtraUseCases struct {
	AdminAdjustUserPoolCredits func(actor userprincipal.Actor, userID string, pool billingdto.CreditPool, amountMicro int64, note string, idempotencyKey ...string) (billingsvc.AdminCreditAdjustResult, error)
	AdminSetUserGroup          func(actor userprincipal.Actor, userID string, groupCode string) (userssvc.AdminSetUserGroupResult, error)
}

type LogsUseCases struct {
	AdminAPICallLogs                        func(ctx context.Context, actor userprincipal.Actor, query adminapp.APICallLogQuery) (*logssvc.APICallLogPage, error)
	AdminAPICallLog                         func(ctx context.Context, actor userprincipal.Actor, id string) (*logsdto.APICallLogView, error)
	AdminAPICallLogMediaResource            func(ctx context.Context, actor userprincipal.Actor, logID string) (*storagedto.Resource, error)
	PrepareAdminAPICallLogReferenceDelivery func(ctx context.Context, actor userprincipal.Actor, logID string, referenceID string) (*storagedto.Resource, error)
	AdminAPICallLogsCSV                     func(ctx context.Context, actor userprincipal.Actor, query adminapp.APICallLogQuery) ([]byte, error)
	AdminDeleteAPICallLogs                  func(ctx context.Context, actor userprincipal.Actor, days int) (int, error)
	AdminQueryFailedVideoTask               func(ctx context.Context, actor userprincipal.Actor, logID string, requestedProviderID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error)
	AdminRecoverVideoByURL                  func(ctx context.Context, actor userprincipal.Actor, logID string, rawURL string, providerRequestID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error)
	AdminRecoverTaskMedia                   func(actor userprincipal.Actor, logID string, refundedBilling string) (*generationdto.Task, error)
	TaskSummaryForOutput                    func(task *generationdto.Task) generationsvc.TaskSummary
	AdminBatchQueryFailedVideoTasks         func(ctx context.Context, actor userprincipal.Actor, logIDs []string) (*generationsvc.ProviderTaskRecoveryBatchResult, error)
	ListAdminSmsLogs                        func(ctx context.Context, q kernel.Query) ([]authdto.SmsSendRecord, int64, error)
	AdminSmsStats                           func(day string) (authdto.SmsSendStats, error)
	// AdminSmsStatsContext 按请求 ctx 统计短信发送数据（供 Wave 2 在 bootstrap 接线优先调用）。
	AdminSmsStatsContext func(ctx context.Context, day string) (authdto.SmsSendStats, error)
	ListAdminLoginLogs   func(ctx context.Context, q kernel.Query) ([]authdto.LoginLog, int64, error)
	ListAdminRiskEvents  func(ctx context.Context, q kernel.Query) ([]authdto.RiskEvent, int64, error)
}
