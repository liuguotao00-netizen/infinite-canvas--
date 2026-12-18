package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
	"mfncanvas/internal/protocol"
)

// errProtocolResultNotReady 表示上游已报告完成，但内联结果或独立结果清单里还没有媒体。
// 能继续回查时，调用方应把它和“完成但没有媒体地址”同样处理，而不是立刻失败。
var errProtocolResultNotReady = errors.New("声明式协议已完成但媒体地址尚未就绪")

const protocolLateResultStage = "上游已完成，等待结果地址"

// finishProtocolAdapterResult 优先消费 create/poll 已返回的内联或 URL 结果；
// 只有插件声明了独立结果端点且当前没有媒体时，才按 ResultAdapter.BuildResult 下载。
// 空响应或下载失败必须向上失败，不能生成伪素材；application/octet-stream 只表示传输层未知类型。
func finishProtocolAdapterResult(ctx context.Context, input generation.Input, adapter protocol.Adapter, request protocol.GenerationRequest, mode, taskID string, result *protocol.Result) (map[string]interface{}, error) {
	mode = strings.TrimSpace(mode)
	transport := protocolTransportFromInput(input)
	if protocolResultHasOutput(mode, result) {
		return finishDeclarativeProtocolResult(ctx, input, mode, result)
	}
	resultAdapter, ok := protocolResultEndpoint(adapter)
	if !ok {
		return finishDeclarativeProtocolResult(ctx, input, mode, result)
	}
	poll := protocol.PollContext{BaseURL: transport.BaseURL, Model: request.Model, Request: request, TaskID: taskID}
	spec, err := resultAdapter.BuildResult(ctx, poll)
	if err != nil {
		return nil, err
	}
	data, mimeType, err := executeProtocolBinaryRequest(withProviderRequestKind(ctx, model.ApiCallRequestKindDownload), transport, spec)
	if err != nil {
		return nil, fmt.Errorf("声明式协议结果下载失败：%w", err)
	}
	if len(data) == 0 {
		return nil, errors.New("声明式协议结果下载返回空内容")
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	if mimeType == "application/json" || strings.HasSuffix(mimeType, "+json") {
		state, parseErr := adapter.ParsePoll(ctx, poll, data)
		if parseErr != nil {
			return nil, fmt.Errorf("解析声明式协议结果清单失败：%w", parseErr)
		}
		if state.Status == protocol.StatusFailed || state.Status == protocol.StatusCancelled {
			msg := strings.TrimSpace(state.Message)
			if msg == "" {
				msg = "上游任务失败"
			}
			return nil, errors.New(msg)
		}
		if !protocolResultHasOutput(mode, state.Result) {
			return nil, errProtocolResultNotReady
		}
		manifestURL, parseErr := protocolRequestURL(transport.BaseURL, spec)
		if parseErr != nil {
			return nil, parseErr
		}
		base, parseErr := url.Parse(manifestURL)
		if parseErr != nil {
			return nil, parseErr
		}
		for _, media := range [][]protocol.MediaReference{state.Result.Images, state.Result.Videos, state.Result.Audios} {
			for index := range media {
				if media[index].URL == "" {
					continue
				}
				reference, err := url.Parse(media[index].URL)
				if err != nil {
					return nil, err
				}
				media[index].URL = base.ResolveReference(reference).String()
			}
		}
		return finishDeclarativeProtocolResult(ctx, input, mode, state.Result)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	reference := protocol.MediaReference{DataURL: "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), MIMEType: mimeType}
	downloaded := &protocol.Result{}
	if result != nil {
		downloaded.Usage = result.Usage
	}
	switch mode {
	case "image":
		downloaded.Images = []protocol.MediaReference{reference}
	case "video":
		downloaded.Videos = []protocol.MediaReference{reference}
	case "audio":
		downloaded.Audios = []protocol.MediaReference{reference}
	default:
		return nil, fmt.Errorf("声明式协议结果下载不支持生成模式 %s", mode)
	}
	return finishDeclarativeProtocolResult(ctx, input, mode, downloaded)
}

func finishDeclarativeProtocolResult(ctx context.Context, input generation.Input, mode string, result *protocol.Result) (map[string]interface{}, error) {
	if result == nil {
		return nil, errProtocolResultNotReady
	}
	mode = strings.TrimSpace(mode)
	transport := protocolTransportFromInput(input)
	switch mode {
	case "text":
		out := map[string]interface{}{"mode": "text", "text": result.Text}
		if strings.TrimSpace(result.Reasoning) != "" {
			out["reasoning"] = result.Reasoning
		}
		if len(result.Usage) > 0 {
			out["usage"] = result.Usage
		}
		return out, nil
	case "image":
		return finishDeclarativeMediaResult(ctx, transport, mode, result.Images)
	case "video":
		out, err := finishDeclarativeMediaResult(ctx, transport, mode, result.Videos)
		if err != nil {
			return nil, err
		}
		return wrapDeclarativeMediaOutput(mode, out), nil
	case "audio":
		out, err := finishDeclarativeMediaResult(ctx, transport, mode, result.Audios)
		if err != nil {
			return nil, err
		}
		return wrapDeclarativeMediaOutput(mode, out), nil
	default:
		return nil, fmt.Errorf("声明式协议不支持生成模式 %s", mode)
	}
}

func finishDeclarativeMediaResult(ctx context.Context, transport protocolTransportConfig, mode string, refs []protocol.MediaReference) (map[string]interface{}, error) {
	if len(refs) == 0 {
		return nil, errProtocolResultNotReady
	}
	task := mediaTaskFromContext(ctx)
	if task != nil && strings.TrimSpace(task.MediaRecoveryJSON) == "" && declarativeMediaNeedsCheckpoint(mode, refs) {
		if err := saveDeclarativeMediaCheckpoint(task, mode, refs); err != nil {
			return nil, &mediaRecoveryError{stage: "checkpoint", cause: err}
		}
	}
	tracked := task != nil && strings.TrimSpace(task.MediaRecoveryJSON) != ""
	if tracked {
		if err := acquireMediaRecoverySlot(); err != nil {
			return nil, &mediaRecoveryError{stage: "download", retryable: true, cause: err}
		}
		defer releaseMediaRecoverySlot()
	}
	items := make([]interface{}, 0, len(refs))
	for _, ref := range refs {
		item, err := declarativeMediaItem(ctx, transport, ref)
		if err != nil {
			if tracked {
				return nil, &mediaRecoveryError{stage: "download", retryable: retryableMediaDownload(err), cause: err}
			}
			return nil, err
		}
		items = append(items, item)
	}
	if tracked {
		rememberRecoveredMedia(task, items)
	}
	return map[string]interface{}{"mode": mode, "images": items}, nil
}

func retryableMediaDownload(err error) bool {
	if retryableMediaRecovery(err) {
		return true
	}
	if err == nil {
		return false
	}
	message := err.Error()
	for _, code := range []string{"HTTP 408", "HTTP 429", "HTTP 500", "HTTP 502", "HTTP 503", "HTTP 504"} {
		if strings.Contains(message, code) {
			return true
		}
	}
	return false
}

func wrapDeclarativeMediaOutput(mode string, out map[string]interface{}) map[string]interface{} {
	if out == nil {
		return nil
	}
	items, _ := out["images"].([]interface{})
	switch strings.TrimSpace(mode) {
	case "video":
		if len(items) > 0 {
			return map[string]interface{}{"mode": "video", "video": items[0], "videos": items}
		}
	case "audio":
		if len(items) > 0 {
			return map[string]interface{}{"mode": "audio", "audio": items[0], "audios": items}
		}
	}
	return out
}

func declarativeMediaItem(ctx context.Context, transport protocolTransportConfig, ref protocol.MediaReference) (map[string]interface{}, error) {
	if data := strings.TrimSpace(ref.DataURL); data != "" {
		return map[string]interface{}{"dataUrl": data, "url": data, "mimeType": ref.MIMEType}, nil
	}
	url := strings.TrimSpace(ref.URL)
	if url == "" {
		return nil, errors.New("声明式协议返回的媒体缺少地址")
	}
	if item, ok := mediaItemFromCheckpoint(mediaTaskFromContext(ctx), url); ok {
		return item, nil
	}
	if strings.HasPrefix(url, "data:") {
		return map[string]interface{}{"dataUrl": url, "url": url, "mimeType": ref.MIMEType}, nil
	}
	if _, err := outbound.ValidateOutboundURL(url); err != nil {
		return nil, err
	}
	startedAt := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	outbound.ApplyOutboundHeaders(req, transport.Headers)
	pcfg := protocolChannelConfig{APIKey: transport.APIKey, SecretKey: transport.SecretKey}
	if err := applyProtocolAuth(req, pcfg, protocol.ManifestAuth{}); err != nil {
		return nil, err
	}
	client := outbound.OutboundHTTPClient(10 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		emitDownloadLog(ctx, url, startedAt, 0, nil, err)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("下载媒体失败 HTTP %d", resp.StatusCode)
		emitDownloadLog(ctx, url, startedAt, resp.StatusCode, nil, statusErr)
		return nil, statusErr
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxProtocolResponseBytes+1))
	if err != nil {
		emitDownloadLog(ctx, url, startedAt, resp.StatusCode, nil, err)
		return nil, err
	}
	emitDownloadLog(ctx, url, startedAt, resp.StatusCode, nil, nil)
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" {
		mimeType = strings.TrimSpace(ref.MIMEType)
	}
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
	item := map[string]interface{}{"dataUrl": dataURL, "url": url, "mimeType": mimeType, "bytes": len(data)}
	if task := mediaTaskFromContext(ctx); task != nil && strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		if tempName, stageErr := stageTaskMediaBytes(data); stageErr == nil {
			item["tempName"] = tempName
			if resourceID, matErr := materializeStagedMedia(task.ID, tempName, data); matErr == nil {
				item["resourceId"] = resourceID
			}
		}
	}
	return item, nil
}

func protocolResultEndpoint(adapter protocol.Adapter) (protocol.ResultAdapter, bool) {
	if adapter == nil {
		return nil, false
	}
	resultAdapter, ok := adapter.(protocol.ResultAdapter)
	capability, hasCapability := adapter.(protocol.ResultCapability)
	return resultAdapter, ok && hasCapability && capability.ResultAvailable()
}

// protocolResultReady：媒体任务要么已带输出，要么有独立结果接口可下载。
func protocolResultReady(mode string, result *protocol.Result, adapter protocol.Adapter) bool {
	mode = strings.TrimSpace(mode)
	if mode != "video" && mode != "audio" && mode != "image" {
		return true
	}
	if protocolResultHasOutput(mode, result) {
		return true
	}
	_, ok := protocolResultEndpoint(adapter)
	return ok
}

func protocolResultHasOutput(mode string, result *protocol.Result) bool {
	if result == nil {
		return false
	}
	switch strings.TrimSpace(mode) {
	case "text":
		return strings.TrimSpace(result.Text) != ""
	case "image":
		return len(result.Images) > 0
	case "video":
		return len(result.Videos) > 0
	case "audio":
		return len(result.Audios) > 0
	default:
		return false
	}
}
