// 本文件定义该 handler 子包新增接口的显式响应 DTO。
package admin

import (
	"encoding/json"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

type okResponse struct {
	OK bool `json:"ok"`
}

type deletedCountResponse struct {
	Deleted int64 `json:"deleted"`
}

type adminCapabilityDefaultsResponse struct {
	CapabilityConfig json.RawMessage `json:"capabilityConfig"`
}

type adminCapabilityTemplatesResponse struct {
	Templates []ModelCapabilityTemplate `json:"templates"`
}

type channelModelBindableProtocolsResponse struct {
	Protocols []channelssvc.ChannelModelBindableProtocol `json:"protocols"`
}

type adminChannelModelsResponse struct {
	Models []channelssvc.AdminChannelModelListItem `json:"models"`
}

type channelRetiredModelsResponse struct {
	Models []string `json:"models"`
}

type channelModelsUpdatedResponse struct {
	Updated int `json:"updated"`
}
