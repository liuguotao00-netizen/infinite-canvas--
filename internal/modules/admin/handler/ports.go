package admin

import (
	context "context"
	json "encoding/json"
	adminsvc "mfncanvas/internal/modules/admin/service"
	authdto "mfncanvas/internal/modules/auth/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channels "mfncanvas/internal/modules/channels"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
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
	ListPromptCategories func() []PromptCategory
	CreatePromptCategory func(item PromptCategory) (PromptCategory, error)
	DeletePromptCategory func(category string) error
	ListPrompts          func(q kernel.Query) (PromptList, error)
	SavePrompt           func(item Prompt) (Prompt, error)
	DeletePrompt         func(id string) error
	DeletePrompts        func(ids []string) error
}

type AdminCapabilityTemplatesUseCases struct {
	AdminDefaultCapabilityConfig  func(actor AuthUser, protocol string, capability string, modelKey string) (json.RawMessage, error)
	AdminListCapabilityTemplates  func(actor AuthUser, capability string) ([]ModelCapabilityTemplate, error)
	AdminCreateCapabilityTemplate func(actor AuthUser, input channelssvc.AdminCapabilityTemplateInput) (ModelCapabilityTemplate, error)
	AdminRenameCapabilityTemplate func(actor AuthUser, id string, name string) (ModelCapabilityTemplate, error)
	AdminDeleteCapabilityTemplate func(actor AuthUser, id string) error
}

type AdminChannelModelsUseCases struct {
	GetAdminChannelModelHealth             func(actor AuthUser, channelID string) (*channels.AdminChannelModelHealthReport, error)
	AdminChannelProtocolSuggestion         func(actor AuthUser, channelID string, providerModelKey string, capability string) (*channelssvc.ChannelProtocolSuggestion, error)
	AdminListChannelModelBindableProtocols func(actor AuthUser, capability string) ([]channelssvc.ChannelModelBindableProtocol, error)
	AdminAllChannelModels                  func(actor AuthUser, query channelssvc.AdminChannelModelsListQuery) ([]channelssvc.AdminChannelModelListItem, error)
	AdminGetChannelModel                   func(actor AuthUser, id string) (channelssvc.AdminChannelModelDetail, error)
	AdminCreateChannelModel                func(actor AuthUser, channelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error)
	AdminPatchChannelModel                 func(actor AuthUser, channelID string, modelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error)
	DeleteAdminChannelModels               func(actor AuthUser, channelID string, ids []string) (int64, error)
	TestAdminChannelModel                  func(ctx context.Context, actor AuthUser, channelID string, input channelssvc.AdminChannelModelSaveInput) (*AdminChannelModelTestResult, error)
	AdminSetChannelModelEnabled            func(actor AuthUser, id string, enabled bool) (channelssvc.AdminChannelModelDetail, error)
	AdminChannelCatalogStatus              func(actor AuthUser, channelID string) (*channelssvc.ChannelCatalogStatus, error)
	ReadAdminChannelCatalog                func(actor AuthUser, channelID string) (*channelssvc.ChannelCatalogDiff, error)
	ImportAdminChannelModels               func(actor AuthUser, channelID string, selected []string) (*channelssvc.AdminChannelModelImportResult, error)
	AdminSetChannelRetiredModels           func(actor AuthUser, channelID string, models []string) ([]string, error)
	BatchUpdateAdminAllChannelModels       func(actor AuthUser, updates []channelssvc.BatchChannelModelUpdate) (int, error)
}

type AdminFinanceUseCases struct {
	GetCreditPolicy  func() (CreditPolicy, error)
	SaveCreditPolicy func(policy CreditPolicy) (CreditPolicy, error)
}

type AdminUsersDetailUseCases struct {
	AdminListUsers        func(actor AuthUser, query kernel.Query, role string, group string) (AdminUserListResponse, error)
	AdminSaveUser         func(ctx context.Context, actor AuthUser, request AdminUserSaveRequest) (AdminUserView, error)
	AdminUserDetail       func(actor AuthUser, userID string) (AdminUserDetailView, error)
	AdminBulkDisableUsers func(actor AuthUser, ids []string) (adminsvc.AdminBulkDisableResult, error)
	AdminUserLedger       func(actor AuthUser, userID string, query kernel.Query) (AdminUserLedgerList, error)
	AdminUserTasks        func(actor AuthUser, userID string) (adminsvc.AdminUserTasksView, error)
	AdminUserAuditEvents  func(actor AuthUser, userID string, query kernel.Query) (audit.AdminAuditEventList, error)
}

type AdminUsersExtraUseCases struct {
	AdminAdjustUserPoolCredits func(actor AuthUser, userID string, pool CreditPool, amountMicro int64, note string) (billingsvc.AdminCreditAdjustResult, error)
	AdminSetUserGroup          func(actor AuthUser, userID string, groupCode string) (userssvc.AdminSetUserGroupResult, error)
}

type LogsUseCases struct {
	AdminAPICallLogs                        func(actor AuthUser, query APICallLogQuery) (*logssvc.APICallLogPage, error)
	AdminAPICallLog                         func(actor AuthUser, id string) (*ApiCallLog, error)
	AdminAPICallLogMediaResource            func(actor AuthUser, logID string) (*storagedto.Resource, error)
	PrepareAdminAPICallLogReferenceDelivery func(actor AuthUser, logID string, referenceID string) (*storagedto.Resource, error)
	AdminAPICallLogsCSV                     func(actor AuthUser, query APICallLogQuery) ([]byte, error)
	AdminDeleteAPICallLogs                  func(actor AuthUser, days int) (int, error)
	AdminQueryFailedVideoTask               func(ctx context.Context, actor AuthUser, logID string, requestedProviderID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error)
	AdminRecoverVideoByURL                  func(ctx context.Context, actor AuthUser, logID string, rawURL string, providerRequestID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error)
	AdminRecoverTaskMedia                   func(actor AuthUser, logID string, refundedBilling string) (*generationdto.Task, error)
	TaskSummaryForOutput                    func(task *generationdto.Task) generationsvc.TaskSummary
	AdminBatchQueryFailedVideoTasks         func(ctx context.Context, actor AuthUser, logIDs []string) (*generationsvc.ProviderTaskRecoveryBatchResult, error)
	ListAdminSmsLogs                        func(q kernel.Query) ([]authdto.SmsSendRecord, int64, error)
	AdminSmsStats                           func(day string) (authdto.SmsSendStats, error)
	ListAdminLoginLogs                      func(q kernel.Query) ([]authdto.LoginLog, int64, error)
	ListAdminRiskEvents                     func(q kernel.Query) ([]authdto.RiskEvent, int64, error)
}
