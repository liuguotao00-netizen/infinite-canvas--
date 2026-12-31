package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	workflowsservice "mfncanvas/internal/modules/workflows/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// InspectAdminRunningHub 使用管理员渠道参数拉取 RunningHub 工作流/应用字段。
func (svc Service) InspectAdminRunningHub(ctx context.Context, index *int, channel channelsdto.ChannelRuntime, input workflowsservice.RunningHubInspectInput) (WorkflowEntry, error) {
	// 若 channel.BaseURL 留空但 input.BaseURL 非空，统一按提交目标校验，防止借 input.BaseURL 绕过同源密钥校验。
	if strings.TrimSpace(channel.BaseURL) == "" && strings.TrimSpace(input.BaseURL) != "" {
		channel.BaseURL = strings.TrimSpace(input.BaseURL)
	}
	resolved, err := svc.resolveAdminChannel(ctx, channel, index)
	if err != nil {
		return WorkflowEntry{}, err
	}
	input.BaseURL, input.APIKey = resolved.BaseURL, resolved.APIKey
	return svc.inspectRunningHub(ctx, input, true)
}

// InspectRunningHub 拉取 RunningHub 工作流或应用的输入字段配置（普通用户入口仅允许官方 HTTPS 域名）。
func (svc Service) InspectRunningHub(ctx context.Context, input workflowsservice.RunningHubInspectInput) (WorkflowEntry, error) {
	return svc.inspectRunningHub(ctx, input, false)
}

func (svc Service) inspectRunningHub(ctx context.Context, input workflowsservice.RunningHubInspectInput, allowCustomBaseURL bool) (WorkflowEntry, error) {
	store := svc.store
	if !allowCustomBaseURL {
		if user, ok := svc.currentUser(ctx); ok && strings.TrimSpace(user.ID) != "" && user.Role != "admin" {
			if err := svc.RequireWorkflowPluginForUser(store, user.ID, "runninghub-workflow-image"); err != nil {
				return WorkflowEntry{}, err
			}
		}
	}
	input.WorkflowID = strings.TrimSpace(input.WorkflowID)
	input.APIKey = strings.TrimSpace(input.APIKey)
	if input.WorkflowID == "" || input.APIKey == "" {
		return WorkflowEntry{}, kernel.BadRequest("请填写工作流 ID 和积分 API Key")
	}
	if input.Kind != "workflow" && input.Kind != "app" {
		return WorkflowEntry{}, kernel.BadRequest("工作流类型无效")
	}
	if input.Capability != "image" && input.Capability != "video" && input.Capability != "audio" {
		return WorkflowEntry{}, kernel.BadRequest("工作流用途无效")
	}
	var (
		root string
		err  error
	)
	if allowCustomBaseURL {
		root, err = workflowsservice.RunningHubBaseURL(input.BaseURL)
	} else {
		root, err = workflowsservice.ValidateUserRunningHubBaseURL(input.BaseURL)
	}
	if err != nil {
		return WorkflowEntry{}, kernel.BadRequest(err.Error())
	}
	endpoint, body := "/api/openapi/getJsonApiFormat", map[string]any{"apiKey": input.APIKey, "workflowId": input.WorkflowID}
	if input.Kind == "app" {
		endpoint, body = "/api/webapp/apiCallDemo", map[string]any{"apiKey": input.APIKey, "webappId": input.WorkflowID}
	}
	var response map[string]any
	if err := svc.runningHubRequest(ctx, root+endpoint, body, &response, nil); err != nil {
		return WorkflowEntry{}, kernel.NewBusinessErrorWithCause(kernel.ReasonBadGateway, "拉取 RunningHub 参数失败", err)
	}
	if code, ok := workflowsservice.RunningHubResponseCode(response); ok && code != 0 {
		return WorkflowEntry{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "拉取 RunningHub 参数失败："+workflowsservice.RunningHubResponseMessage(response))
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		return WorkflowEntry{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "RunningHub 参数响应缺少 data")
	}
	entry := WorkflowEntry{Provider: "runninghub", Kind: input.Kind, WorkflowID: input.WorkflowID, Title: strings.TrimSpace(input.Title), Capability: input.Capability, Enabled: true, Fields: []settingsdto.WorkflowFieldMapping{}}
	if entry.Title == "" {
		entry.Title = input.WorkflowID
	}
	if input.Kind == "app" {
		entry.Fields = workflowsservice.RunningHubAppFields(data["nodeInfoList"], input.Capability)
		return entry, nil
	}
	workflow := map[string]any{}
	switch prompt := data["prompt"].(type) {
	case string:
		if err := json.Unmarshal([]byte(prompt), &workflow); err != nil {
			return WorkflowEntry{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "RunningHub 工作流 JSON 格式错误")
		}
	case map[string]any:
		workflow = prompt
	default:
		return WorkflowEntry{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "RunningHub 参数响应缺少工作流 JSON")
	}
	entry.WorkflowJSON = workflow
	entry.Fields = workflowsservice.DiscoverWorkflowFields(workflow, input.Capability)
	return entry, nil
}

// resolveAdminChannel 解析管理员渠道探查目标；
// 当调用方留空 APIKey 时仅允许在目标 BaseURL 与已存渠道一致（或未指定 BaseURL 时沿用已存 BaseURL）下回填旧密钥，
// 若提交了与已存渠道不同的 BaseURL 则严禁回填旧 APIKey，防止将隐藏密钥发送到第三方地址。
func (svc Service) resolveAdminChannel(ctx context.Context, channel channelsdto.ChannelRuntime, index *int) (channelsdto.ChannelRuntime, error) {
	resolved := channel
	submittedBaseURL := strings.TrimSpace(resolved.BaseURL)
	if strings.TrimSpace(resolved.APIKey) == "" && svc.deps.LoadSystemChannels != nil {
		saved, err := svc.deps.LoadSystemChannels(svc.store)
		if err != nil {
			return channelsdto.ChannelRuntime{}, err
		}
		matched, ok := matchSavedRunningHubChannel(resolved, saved, index)
		if ok {
			sameOrigin := submittedBaseURL == "" || workflowsservice.SameRunningHubBaseURL(submittedBaseURL, matched.BaseURL)
			if sameOrigin {
				if submittedBaseURL == "" {
					resolved.BaseURL = matched.BaseURL
				}
				if strings.TrimSpace(resolved.Name) == "" {
					resolved.Name = matched.Name
				}
				resolved.APIKey = matched.APIKey
				if strings.TrimSpace(resolved.APIKey) == "" && svc.deps.AcquireChannelRuntime != nil && strings.TrimSpace(matched.ID) != "" {
					if rt, found, acqErr := svc.deps.AcquireChannelRuntime(ctx, svc.store, matched.ID, channelssvc.KeySelectOptions{}); acqErr != nil {
						return channelsdto.ChannelRuntime{}, acqErr
					} else if found {
						resolved.APIKey = rt.APIKey
						resolved.SelectedKeyID = rt.SelectedKeyID
						resolved.SelectedKeyMasked = rt.SelectedKeyMasked
					}
				}
			}
		}
	}
	if strings.TrimSpace(resolved.BaseURL) == "" {
		return channelsdto.ChannelRuntime{}, kernel.BadRequest("缺少接口地址")
	}
	if strings.TrimSpace(resolved.APIKey) == "" {
		return channelsdto.ChannelRuntime{}, kernel.BadRequest("缺少 API Key")
	}
	return resolved, nil
}

func matchSavedRunningHubChannel(channel channelsdto.ChannelRuntime, saved []channelsdto.ChannelRuntime, index *int) (channelsdto.ChannelRuntime, bool) {
	if id := strings.TrimSpace(channel.ID); id != "" {
		for _, item := range saved {
			if item.ID == id {
				return item, true
			}
		}
		return channelsdto.ChannelRuntime{}, false
	}
	if name := strings.TrimSpace(channel.Name); name != "" && strings.TrimSpace(channel.BaseURL) != "" {
		for _, item := range saved {
			if strings.TrimSpace(item.Name) == name && workflowsservice.SameRunningHubBaseURL(channel.BaseURL, item.BaseURL) {
				return item, true
			}
		}
	}
	if index != nil && *index >= 0 && *index < len(saved) {
		return saved[*index], true
	}
	return channelsdto.ChannelRuntime{}, false
}

func (svc Service) runningHubRequest(ctx context.Context, endpoint string, payload any, target *map[string]any, capture *LogEntry) error {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if capture != nil {
		capture.Path, capture.Method, capture.UpstreamURL = endpoint, http.MethodPost, endpoint
		capture.StatusCode, capture.RequestBody, capture.ResponseBody = 0, "", ""
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	secret := ""
	if capture != nil {
		if body, ok := payload.(map[string]any); ok {
			secret, _ = body["apiKey"].(string)
		}
		capture.RequestBody = string(workflowsservice.WorkflowLogJSON(string(encoded), secret))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if svc.deps.SafeProxyHTTPClient == nil {
		return kernel.NewBusinessError(kernel.ReasonUnavailable, "HTTP 客户端未初始化")
	}
	response, err := svc.deps.SafeProxyHTTPClient().Do(request)
	if err != nil {
		return newRunningHubRequestError(0, true, "上游接口无响应或不可达")
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if capture != nil {
		capture.StatusCode = response.StatusCode
		capture.ResponseBody = string(workflowsservice.WorkflowLogJSON(string(data), secret))
	}
	if err != nil || len(data) > 8<<20 {
		return newRunningHubRequestError(response.StatusCode, true, "上游参数响应过大或读取失败")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		// 与 generation/provider_dispatch 共用唯一状态规则：仅明确 4xx 业务拒绝（含 429 限流）才算未受理；
		// 408/409/425、5xx 与未知状态都可能已被上游创建/处理，必须按结果未知处理。
		ambiguous := !taskstate.IsDefinitiveRejectionStatus(response.StatusCode)
		return newRunningHubRequestError(response.StatusCode, ambiguous, fmt.Sprintf("上游返回 HTTP %d", response.StatusCode))
	}
	if err := json.Unmarshal(data, target); err != nil {
		return newRunningHubRequestError(response.StatusCode, true, "上游参数响应不是有效 JSON")
	}
	return nil
}

// runningHubRequestError 区分 RunningHub 请求的失败形态：
// 传输层错误、408/409/425/5xx、响应过大或不可解析时上游是否已处理未知（ambiguous），
// 其余 4xx 业务拒绝（含 429 限流拒绝）才视为明确未受理。
type runningHubRequestError struct {
	cause     *kernel.AppError
	ambiguous bool
}

func newRunningHubRequestError(status int, ambiguous bool, message string) *runningHubRequestError {
	reason := kernel.ReasonBadGateway
	if status == 0 {
		reason = kernel.ReasonUnavailable
	}
	return &runningHubRequestError{cause: kernel.NewBusinessError(reason, message), ambiguous: ambiguous}
}

func (e *runningHubRequestError) Error() string { return e.cause.Error() }
func (e *runningHubRequestError) Unwrap() error { return e.cause }

// isRunningHubSubmitAmbiguous 判断创建请求失败后上游是否可能已创建任务。
func isRunningHubSubmitAmbiguous(err error) bool {
	var requestErr *runningHubRequestError
	return errors.As(err, &requestErr) && requestErr.ambiguous
}
