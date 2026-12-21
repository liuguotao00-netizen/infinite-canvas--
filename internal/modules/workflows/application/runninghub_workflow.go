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
	settingsdto "mfncanvas/internal/modules/settings/dto"
	workflowsservice "mfncanvas/internal/modules/workflows/service"
)

// InspectAdminRunningHub 使用管理员渠道参数拉取 RunningHub 工作流/应用字段。
func (svc Service) InspectAdminRunningHub(ctx context.Context, index *int, channel channelsdto.ChannelRuntime, input workflowsservice.RunningHubInspectInput) (WorkflowEntry, error) {
	resolved, err := svc.resolveAdminChannel(channel, index)
	if err != nil {
		return WorkflowEntry{}, err
	}
	input.BaseURL, input.APIKey = resolved.BaseURL, resolved.APIKey
	return svc.InspectRunningHub(ctx, input)
}

// InspectRunningHub 拉取 RunningHub 工作流或应用的输入字段配置。
func (svc Service) InspectRunningHub(ctx context.Context, input workflowsservice.RunningHubInspectInput) (WorkflowEntry, error) {
	store := svc.store
	if user, ok := svc.currentUser(ctx); ok && strings.TrimSpace(user.ID) != "" && user.Role != "admin" {
		if err := svc.RequireWorkflowPluginForUser(store, user.ID, "runninghub-workflow-image"); err != nil {
			return WorkflowEntry{}, err
		}
	}
	input.WorkflowID = strings.TrimSpace(input.WorkflowID)
	input.APIKey = strings.TrimSpace(input.APIKey)
	if input.WorkflowID == "" || input.APIKey == "" {
		return WorkflowEntry{}, errors.New("请填写工作流 ID 和积分 API Key")
	}
	if input.Kind != "workflow" && input.Kind != "app" {
		return WorkflowEntry{}, errors.New("工作流类型无效")
	}
	if input.Capability != "image" && input.Capability != "video" && input.Capability != "audio" {
		return WorkflowEntry{}, errors.New("工作流用途无效")
	}
	root, err := workflowsservice.RunningHubBaseURL(input.BaseURL)
	if err != nil {
		return WorkflowEntry{}, err
	}
	endpoint, body := "/api/openapi/getJsonApiFormat", map[string]any{"apiKey": input.APIKey, "workflowId": input.WorkflowID}
	if input.Kind == "app" {
		endpoint, body = "/api/webapp/apiCallDemo", map[string]any{"apiKey": input.APIKey, "webappId": input.WorkflowID}
	}
	var response map[string]any
	if err := svc.runningHubRequest(ctx, root+endpoint, body, &response, nil); err != nil {
		return WorkflowEntry{}, fmt.Errorf("拉取 RunningHub 参数失败：%w", err)
	}
	if code, ok := workflowsservice.RunningHubResponseCode(response); ok && code != 0 {
		return WorkflowEntry{}, fmt.Errorf("拉取 RunningHub 参数失败：%s", workflowsservice.RunningHubResponseMessage(response))
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		return WorkflowEntry{}, errors.New("RunningHub 参数响应缺少 data")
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
			return WorkflowEntry{}, errors.New("RunningHub 工作流 JSON 格式错误")
		}
	case map[string]any:
		workflow = prompt
	default:
		return WorkflowEntry{}, errors.New("RunningHub 参数响应缺少工作流 JSON")
	}
	entry.WorkflowJSON = workflow
	entry.Fields = workflowsservice.DiscoverWorkflowFields(workflow, input.Capability)
	return entry, nil
}

func (svc Service) resolveAdminChannel(channel channelsdto.ChannelRuntime, index *int) (channelsdto.ChannelRuntime, error) {
	resolved := channel
	if strings.TrimSpace(resolved.APIKey) == "" && svc.deps.LoadSystemChannels != nil {
		saved, err := svc.deps.LoadSystemChannels(svc.store)
		if err != nil {
			return channelsdto.ChannelRuntime{}, err
		}
		if index != nil && *index >= 0 && *index < len(saved) {
			if resolved.APIKey == "" {
				resolved.APIKey = saved[*index].APIKey
			}
			if resolved.BaseURL == "" {
				resolved.BaseURL = saved[*index].BaseURL
			}
			if resolved.Name == "" {
				resolved.Name = saved[*index].Name
			}
		}
		if resolved.APIKey == "" {
			for _, savedChannel := range saved {
				if resolved.ID != "" && savedChannel.ID == resolved.ID || resolved.Name != "" && savedChannel.Name == resolved.Name && savedChannel.BaseURL == resolved.BaseURL {
					resolved.APIKey = savedChannel.APIKey
					break
				}
			}
		}
	}
	if strings.TrimSpace(resolved.BaseURL) == "" {
		return channelsdto.ChannelRuntime{}, errors.New("缺少接口地址")
	}
	if strings.TrimSpace(resolved.APIKey) == "" {
		return channelsdto.ChannelRuntime{}, errors.New("缺少 API Key")
	}
	return resolved, nil
}

func (svc Service) runningHubRequest(ctx context.Context, endpoint string, payload any, target *map[string]any, capture *LogEntry) error {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if capture != nil {
		capture.Path, capture.Method = endpoint, http.MethodPost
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
		return errors.New("HTTP 客户端未初始化")
	}
	response, err := svc.deps.SafeProxyHTTPClient().Do(request)
	if err != nil {
		return errors.New("上游接口无响应或不可达")
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if capture != nil {
		capture.StatusCode = response.StatusCode
		capture.ResponseBody = string(workflowsservice.WorkflowLogJSON(string(data), secret))
	}
	if err != nil || len(data) > 8<<20 {
		return errors.New("上游参数响应过大或读取失败")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("上游返回 HTTP %d", response.StatusCode)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return errors.New("上游参数响应不是有效 JSON")
	}
	return nil
}
