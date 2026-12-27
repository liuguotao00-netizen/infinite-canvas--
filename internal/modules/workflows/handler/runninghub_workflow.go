package workflows

import (
	"net/http"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/httpx"
)

// RunningHubInspect 用户侧检查 RunningHub 工作流并解析字段映射。
func (endpoints Endpoints) RunningHubInspect(w http.ResponseWriter, r *http.Request) {
	var input workflowssvc.RunningHubInspectInput
	if err := httpx.DecodeJSONWithLimit(w, r, &input, 1<<20); err != nil {
		return
	}
	entry, err := endpoints.RunninghubWorkflowUseCases.InspectRunningHub(r.Context(), input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, entry)
}

type adminRunningHubInspectRequest struct {
	Index   *int                                `json:"index"`
	Channel channelsdto.ModelChannel            `json:"channel"`
	Input   workflowssvc.RunningHubInspectInput `json:"input"`
}

// AdminRunningHubInspect 管理端使用指定渠道配置检查 RunningHub 工作流（1 MiB 上限）。
func (endpoints Endpoints) AdminRunningHubInspect(w http.ResponseWriter, r *http.Request) {
	var request adminRunningHubInspectRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &request, 1<<20); err != nil {
		return
	}
	ch := request.Channel
	runtimeChannel := channelsdto.ChannelRuntime{
		ID: ch.ID, APIFormat: ch.APIFormat, Name: ch.Name, BaseURL: ch.BaseURL, APIKey: ch.APIKey,
		Models: ch.Models, BridgeID: ch.BridgeID,
		MediaTransport: ch.MediaTransport, Timeout: ch.Timeout, Enabled: ch.Enabled, Remark: ch.Remark,
	}
	entry, err := endpoints.RunninghubWorkflowUseCases.InspectAdminRunningHub(r.Context(), request.Index, runtimeChannel, request.Input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, entry)
}
