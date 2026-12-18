package handler

import (
	"encoding/json"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

// 以下结构体是各接口响应的显式契约，避免用 map[string]any 拼装响应导致字段漂移。

type itemsTotalResponse[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

type okResponse struct {
	OK bool `json:"ok"`
}

type deletedResponse struct {
	Deleted bool `json:"deleted"`
}

type deletedCountResponse struct {
	Deleted int64 `json:"deleted"`
}

type stoppedResponse struct {
	Stopped bool `json:"stopped"`
}

type acceptedResponse struct {
	Accepted bool `json:"accepted"`
}

type acknowledgedResponse struct {
	Acknowledged bool `json:"acknowledged"`
}

type idResponse struct {
	ID string `json:"id"`
}

type disabledResponse struct {
	Disabled bool `json:"disabled"`
}

type adminAPICallLogResponse struct {
	Log *model.ApiCallLog `json:"log"`
}

type taskResponse struct {
	Task service.TaskSummary `json:"task"`
}

type adminCapabilityDefaultsResponse struct {
	CapabilityConfig json.RawMessage `json:"capabilityConfig"`
}

type adminCapabilityTemplatesResponse struct {
	Templates []model.ModelCapabilityTemplate `json:"templates"`
}

type channelModelBindableProtocolsResponse struct {
	Protocols []service.ChannelModelBindableProtocol `json:"protocols"`
}

type adminChannelModelsResponse struct {
	Models []service.AdminChannelModelListItem `json:"models"`
}

type channelModelCatalogResponse struct {
	Models []service.ChannelModelCatalogItem `json:"models"`
}

type channelRetiredModelsResponse struct {
	Models []string `json:"models"`
}

type channelModelsUpdatedResponse struct {
	Updated int `json:"updated"`
}

type billingAutoRefundSettingResponse struct {
	Setting model.BillingAutoRefundSetting `json:"setting"`
}

type captchaResponse struct {
	ID        string `json:"id"`
	Image     string `json:"image"`
	ExpiresIn int    `json:"expiresIn"`
}

type smsTicketResponse struct {
	SmsTicket        string `json:"smsTicket"`
	ExpiresInSeconds int    `json:"expiresInSeconds"`
}

type smsSendResponse struct {
	RequestID         string `json:"requestId"`
	RetryAfterSeconds int    `json:"retryAfterSeconds"`
}

type smsStatusResponse struct {
	RequestID string `json:"requestId"`
	Status    string `json:"status"`
	Error     string `json:"error"`
}

type bannersResponse struct {
	Banners []model.BannerAnnouncement `json:"banners"`
}

type bannerResponse struct {
	Banner *model.BannerAnnouncement `json:"banner"`
}

type comfyBridgePollResponse struct {
	Request             *service.ComfyBridgeJob `json:"request"`
	CleanupAcknowledged bool                    `json:"cleanupAcknowledged"`
}

type comfyBridgeLeaseResponse struct {
	Accepted       bool      `json:"accepted"`
	LeaseExpiresAt time.Time `json:"leaseExpiresAt"`
}

type featureAvailabilityResponse struct {
	Features service.FeatureAvailability `json:"features"`
}

type publicLogicalModelsResponse struct {
	Models []service.PublicLogicalModel `json:"models"`
}

type adminLogicalModelsResponse struct {
	Models []service.AdminLogicalModel `json:"models"`
}

type modelQuoteResponse struct {
	Quote *service.ModelQuote `json:"quote"`
}

type adminLogicalModelResponse struct {
	Model *service.AdminLogicalModel `json:"model"`
}

type paymentReconciliationRunsResponse struct {
	Runs     []service.PaymentReconcileRunView `json:"runs"`
	Total    int64                             `json:"total"`
	Page     int                               `json:"page"`
	PageSize int                               `json:"pageSize"`
}

type paymentReconciliationItemsResponse struct {
	Run   service.PaymentReconcileRunView    `json:"run"`
	Items []service.PaymentReconcileItemView `json:"items"`
	Total int                                `json:"total"`
}

type pluginStatusesResponse struct {
	Statuses map[string]string                  `json:"statuses"`
	States   map[string]service.PluginStateView `json:"states"`
}

type pluginsResponse struct {
	Plugins []service.AdminPluginListItem      `json:"plugins"`
	States  map[string]service.PluginStateView `json:"states"`
}

type pluginProvidersResponse struct {
	Providers []service.PluginProviderCatalogItem `json:"providers"`
}

type pluginResponse struct {
	Plugin service.AdminPluginListItem `json:"plugin"`
}

type adminPluginStateResponse struct {
	State service.AdminPluginStateView `json:"state"`
}

type pluginStateResponse struct {
	State service.PluginStateView `json:"state"`
}

type requestProtocolsResponse struct {
	Protocols []service.RequestProtocolView `json:"protocols"`
}

type requestProtocolResponse struct {
	Protocol *service.RequestProtocolView `json:"protocol"`
}

type resourceAccessResponse struct {
	Items []service.ResourceAccessResult `json:"items"`
}

type assetResponse struct {
	Asset model.AssetSummary `json:"asset"`
}

type assetsResponse struct {
	Assets []json.RawMessage `json:"assets"`
}

type assetIDsResponse struct {
	IDs []string `json:"ids"`
}

type assetFoldersResponse struct {
	Folders []model.AssetFolder `json:"folders"`
}

type assetFolderResponse struct {
	Folder model.AssetFolder `json:"folder"`
}

type moveAssetsToFolderResponse struct {
	AssetIDs []string `json:"assetIds"`
	FolderID string   `json:"folderId"`
}

type taskTextErrorPayload struct {
	Message string `json:"message"`
}

type taskTextDeltaPayload struct {
	Sequence int64  `json:"sequence"`
	Content  string `json:"content"`
}

type apiLogCleanupResponse struct {
	Removed int `json:"removed"`
}
