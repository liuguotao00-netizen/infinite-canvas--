// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package channels

import (
	channelssvc "mfncanvas/internal/modules/channels/service"
)

type okResponse struct {
	OK bool `json:"ok"`
}

type channelModelCatalogResponse struct {
	Models []channelssvc.ChannelModelCatalogItem `json:"models"`
}

type publicLogicalModelsResponse struct {
	Models []channelssvc.PublicLogicalModel `json:"models"`
}

type adminLogicalModelsResponse struct {
	Models []channelssvc.AdminLogicalModel `json:"models"`
}

type modelQuoteResponse struct {
	Quote *channelssvc.ModelQuote `json:"quote"`
}

type adminLogicalModelResponse struct {
	Model *channelssvc.AdminLogicalModel `json:"model"`
}
