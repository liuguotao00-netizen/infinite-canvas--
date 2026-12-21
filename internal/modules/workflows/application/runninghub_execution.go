package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	workflowsservice "mfncanvas/internal/modules/workflows/service"
)

// SubmitRunningHubTask 提交 RunningHub 工作流/应用任务并返回上游任务 ID。
func (svc Service) SubmitRunningHubTask(ctx context.Context, channel channelsdto.ChannelRuntime, entry WorkflowEntry, input workflowsservice.WorkflowRunInput, overrides []workflowsservice.WorkflowOverride, capture *LogEntry) (string, error) {
	root, err := workflowsservice.RunningHubBaseURL(channel.BaseURL)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(channel.APIKey) == "" {
		return "", errors.New("RunningHub 积分 API Key 未配置")
	}
	uploaded := map[string]string{}
	nodeInfo := make([]map[string]string, 0, len(overrides))
	fieldByID := make(map[string]settingsdto.WorkflowFieldMapping, len(entry.Fields))
	for _, field := range entry.Fields {
		fieldByID[field.NodeID+"::"+field.FieldName] = field
	}
	for _, field := range overrides {
		if capture != nil {
			capture.Path, capture.Method = "", ""
			capture.StatusCode, capture.RequestBody, capture.ResponseBody = 0, "", ""
		}
		mapping := fieldByID[field.NodeID+"::"+field.FieldName]
		value := field.Value
		if media, ok := value.(map[string]any); ok {
			mediaID, _ := media["mediaId"].(string)
			if mediaID == "" {
				return "", fmt.Errorf("字段 %s.%s 的媒体引用无效", field.NodeID, field.FieldName)
			}
			name := uploaded[mediaID]
			if name == "" {
				source, err := workflowsservice.WorkflowMediaSource(input, mediaID)
				if err != nil {
					return "", err
				}
				name, err = svc.uploadRunningHubReference(ctx, root, channel.UploadAPIKey, source, capture)
				if err != nil {
					return "", err
				}
				uploaded[mediaID] = name
			}
			value = name
		}
		encodedValue := workflowsservice.RunningHubScalarString(value)
		if !workflowsservice.ShouldSendRunningHubWorkflowField(entry.WorkflowJSON, mapping, encodedValue) {
			continue
		}
		nodeInfo = append(nodeInfo, map[string]string{"nodeId": field.NodeID, "fieldName": field.FieldName, "fieldValue": encodedValue})
	}
	endpoint := "/task/openapi/create"
	body := map[string]any{"apiKey": channel.APIKey, "workflowId": entry.WorkflowID}
	if len(nodeInfo) > 0 {
		body["nodeInfoList"] = nodeInfo
	}
	if entry.Kind == "app" {
		endpoint = "/task/openapi/ai-app/run"
		delete(body, "workflowId")
		body["webappId"] = entry.WorkflowID
	}
	var response map[string]any
	if err := svc.runningHubRequest(ctx, root+endpoint, body, &response, capture); err != nil {
		return "", fmt.Errorf("RunningHub 提交失败：%w", err)
	}
	if code, valid := workflowsservice.RunningHubDirectCode(response); valid && code != 0 {
		return "", fmt.Errorf("RunningHub 提交失败：%s", workflowsservice.RunningHubResponseMessage(response))
	}
	taskID := workflowsservice.RunningHubTaskID(response)
	if taskID == "" {
		return "", errors.New("RunningHub 提交未返回 taskId")
	}
	return taskID, nil
}

// PollRunningHubTask 查询 RunningHub 任务状态并返回归一化产物 URL。
func (svc Service) PollRunningHubTask(ctx context.Context, channel channelsdto.ChannelRuntime, taskID string, capture *LogEntry) ([]string, bool, error) {
	root, err := workflowsservice.RunningHubBaseURL(channel.BaseURL)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", workflowsservice.ErrRunningHubTaskTerminal, err)
	}
	requestCapture := capture
	if requestCapture == nil {
		requestCapture = &LogEntry{}
	}
	var response map[string]any
	if err := svc.runningHubRequest(ctx, root+"/task/openapi/outputs", map[string]any{"apiKey": channel.APIKey, "taskId": taskID}, &response, requestCapture); err != nil {
		if requestCapture.StatusCode >= 400 && requestCapture.StatusCode < 500 && requestCapture.StatusCode != http.StatusTooManyRequests {
			return nil, false, fmt.Errorf("%w: %v", workflowsservice.ErrRunningHubTaskTerminal, err)
		}
		return nil, false, err
	}
	code, valid := workflowsservice.RunningHubResponseCode(response)
	if !valid && len(workflowsservice.RunningHubOutputURLs(response["data"])) == 0 {
		return nil, false, errors.New("RunningHub 查询响应缺少状态和产物")
	}
	switch code {
	case 805, 806:
		return nil, false, fmt.Errorf("%w: %s", workflowsservice.ErrRunningHubTaskTerminal, workflowsservice.RunningHubResponseMessage(response))
	case 804, 813:
		return nil, false, nil
	}
	if code != 0 {
		return nil, false, nil
	}
	urls := workflowsservice.RunningHubOutputURLs(response["data"])
	if len(urls) == 0 {
		return nil, false, fmt.Errorf("%w: RunningHub 任务完成但没有返回产物", workflowsservice.ErrRunningHubTaskTerminal)
	}
	for index, value := range urls {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme == "javascript" {
			return nil, false, fmt.Errorf("%w: RunningHub 产物 URL 无效", workflowsservice.ErrRunningHubTaskTerminal)
		}
		if strings.HasPrefix(value, "//") {
			urls[index] = "https:" + value
		} else if !parsed.IsAbs() {
			urls[index] = root + "/" + strings.TrimLeft(value, "/")
		} else if strings.EqualFold(parsed.Host, "rh-images-1252422369.cos.ap-beijing.myqcloud.com") {
			parsed.Host = "rh-images.xiaoyaoyou.com"
			urls[index] = parsed.String()
		}
	}
	return urls, true, nil
}

func (svc Service) uploadRunningHubReference(ctx context.Context, root, apiKey, raw string, capture *LogEntry) (string, error) {
	if capture != nil {
		capture.Path, capture.Method = root+"/task/openapi/upload", http.MethodPost
		capture.StatusCode, capture.RequestBody, capture.ResponseBody = 0, "", ""
	}
	if strings.TrimSpace(apiKey) == "" {
		return "", errors.New("参考素材上传需要 RunningHub 企业级 API Key")
	}
	data, mimeType, err := svc.readWorkflowMedia(ctx, raw, 64<<20)
	if err != nil {
		return "", err
	}
	if len(data) > 30<<20 {
		return "", errors.New("RunningHub 上传素材不能超过 30MB")
	}
	if capture != nil {
		logged, _ := json.Marshal(map[string]any{"fileType": "input", "contentType": mimeType, "size": len(data)})
		capture.RequestBody = string(logged)
	}
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	_ = writer.WriteField("apiKey", apiKey)
	_ = writer.WriteField("fileType", "input")
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": "workflow-input" + workflowsservice.WorkflowExtension(mimeType)}))
	header.Set("Content-Type", mimeType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, root+"/task/openapi/upload", body)
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if svc.deps.SafeProxyHTTPClient == nil {
		return "", errors.New("HTTP 客户端未初始化")
	}
	response, err := svc.deps.SafeProxyHTTPClient().Do(request)
	if err != nil {
		return "", errors.New("RunningHub 素材上传接口不可达")
	}
	defer response.Body.Close()
	encoded, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if capture != nil {
		capture.StatusCode = response.StatusCode
		capture.ResponseBody = string(workflowsservice.WorkflowLogJSON(string(encoded), apiKey))
	}
	if err != nil || len(encoded) > 2<<20 || response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("RunningHub 素材上传失败 HTTP %d", response.StatusCode)
	}
	var parsed map[string]any
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return "", errors.New("RunningHub 素材上传响应无效")
	}
	if code, valid := workflowsservice.RunningHubResponseCode(parsed); valid && code != 0 {
		return "", errors.New(workflowsservice.RunningHubResponseMessage(parsed))
	}
	for _, container := range []any{parsed, parsed["data"]} {
		if data, ok := container.(map[string]any); ok {
			for _, key := range []string{"fileName", "file_name", "filename", "name"} {
				if name := workflowsservice.StringValue(data[key]); name != "" {
					return name, nil
				}
			}
		}
	}
	return "", errors.New("RunningHub 上传响应缺少 fileName")
}

func (svc Service) readWorkflowMedia(ctx context.Context, raw string, dataURLLimit int) ([]byte, string, error) {
	if strings.HasPrefix(raw, "data:") {
		comma := strings.IndexByte(raw, ',')
		if comma < 0 {
			return nil, "", errors.New("素材 data URL 无效")
		}
		mimeType := strings.Split(strings.TrimPrefix(raw[:comma], "data:"), ";")[0]
		data, err := base64.StdEncoding.DecodeString(raw[comma+1:])
		if err != nil || len(data) == 0 || (dataURLLimit > 0 && len(data) > dataURLLimit) {
			return nil, "", errors.New("素材编码无效或超过 64MB")
		}
		return data, mimeType, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" {
		return nil, "", errors.New("参考素材只接受 data URL 或 HTTPS 链接")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", err
	}
	if svc.deps.SafeProxyHTTPClient == nil {
		return nil, "", errors.New("HTTP 客户端未初始化")
	}
	response, err := svc.deps.SafeProxyHTTPClient().Do(request)
	if err != nil {
		return nil, "", errors.New("参考素材下载失败")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", fmt.Errorf("参考素材下载失败 HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (64<<20)+1))
	if err != nil || len(data) > 64<<20 {
		return nil, "", errors.New("参考素材超过 64MB")
	}
	return data, strings.Split(response.Header.Get("Content-Type"), ";")[0], nil
}
