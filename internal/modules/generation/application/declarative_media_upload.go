package application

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

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
)

// finishProtocolAdapterResult 优先消费 create/poll 已返回的内联或 URL 结果；
// 只有插件声明了独立结果端点且当前没有媒体时，才按 ResultAdapter.BuildResult 下载。
func (svc Service) finishProtocolAdapterResult(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, mode, taskID string, result *protocol.Result) (map[string]interface{}, error) {
	mode = strings.TrimSpace(mode)
	transport := generationsvc.ProtocolTransportFromInput(input)
	if generationsvc.ProtocolResultHasOutput(mode, result) {
		return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, result)
	}
	resultAdapter, ok := generationsvc.ProtocolResultEndpoint(adapter)
	if !ok {
		return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, result)
	}
	poll := protocol.PollContext{BaseURL: transport.BaseURL, Model: request.Model, Request: request, TaskID: taskID}
	spec, err := resultAdapter.BuildResult(ctx, poll)
	if err != nil {
		return nil, err
	}
	limit, limitErr := svc.generatedFileByteLimit(store)
	if limitErr != nil {
		return nil, limitErr
	}
	downloadedResp, err := svc.executeProtocolResultStream(store, generationsvc.WithProviderRequestKind(ctx, requestKindDownload), transport, spec, limit)
	if err != nil {
		return nil, fmt.Errorf("声明式协议结果下载失败：%w", err)
	}
	if downloadedResp.file != nil {
		defer downloadedResp.file.CloseAndRemove()
	}
	mimeType := strings.TrimSpace(strings.Split(downloadedResp.mimeType, ";")[0])
	if len(downloadedResp.jsonBody) > 0 {
		state, parseErr := adapter.ParsePoll(ctx, poll, downloadedResp.jsonBody)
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
		if !generationsvc.ProtocolResultHasOutput(mode, state.Result) {
			return nil, generationsvc.ErrProtocolResultNotReady
		}
		manifestURL, parseErr := generationsvc.ProtocolRequestURL(transport.BaseURL, spec)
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
		return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, state.Result)
	}
	if downloadedResp.file == nil || downloadedResp.file.Size <= 0 {
		return nil, errors.New("声明式协议结果下载返回空内容")
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	task := generationsvc.MediaTaskFromContext(ctx)
	persistDirectly := task != nil && strings.TrimSpace(task.UserID) != "" && svc.deps.Storage.StoreGeneratedResourceFile != nil
	if persistDirectly {
		item, persistErr := svc.persistDeclarativeMediaFile(ctx, store, task, mimeType, downloadedResp.file)
		if persistErr != nil {
			return nil, persistErr
		}
		out := map[string]interface{}{"mode": mode, "images": []interface{}{item}}
		switch mode {
		case "image":
			if result != nil && len(result.Usage) > 0 {
				out["usage"] = result.Usage
			}
			return out, nil
		case "video", "audio":
			wrapped := generationsvc.WrapDeclarativeMediaOutput(mode, out)
			if result != nil && len(result.Usage) > 0 {
				wrapped["usage"] = result.Usage
			}
			return wrapped, nil
		default:
			return nil, fmt.Errorf("声明式协议结果下载不支持生成模式 %s", mode)
		}
	}
	// 非任务持久化预览场景（如独立协议单测）：受 MaxProtocolResponseBytes 保护读取并保留兼容返回。
	if downloadedResp.file.Size > generationsvc.MaxProtocolResponseBytes {
		return nil, fmt.Errorf("声明式协议结果超过非流式预览 %d MB 限制", generationsvc.MaxProtocolResponseBytes>>20)
	}
	data, readErr := io.ReadAll(downloadedResp.file.File)
	if readErr != nil {
		return nil, readErr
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
	return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, downloaded)
}

func (svc Service) finishDeclarativeProtocolResult(store *gorm.DB, ctx context.Context, input channelsvc.Input, mode string, result *protocol.Result) (map[string]interface{}, error) {
	if result == nil {
		return nil, generationsvc.ErrProtocolResultNotReady
	}
	mode = strings.TrimSpace(mode)
	transport := generationsvc.ProtocolTransportFromInput(input)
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
		out, err := svc.finishDeclarativeMediaResult(store, ctx, transport, mode, result.Images)
		if err != nil {
			return nil, err
		}
		if len(result.Usage) > 0 {
			out["usage"] = result.Usage
		}
		return out, nil
	case "video":
		out, err := svc.finishDeclarativeMediaResult(store, ctx, transport, mode, result.Videos)
		if err != nil {
			return nil, err
		}
		wrapped := generationsvc.WrapDeclarativeMediaOutput(mode, out)
		if len(result.Usage) > 0 {
			wrapped["usage"] = result.Usage
		}
		return wrapped, nil
	case "audio":
		out, err := svc.finishDeclarativeMediaResult(store, ctx, transport, mode, result.Audios)
		if err != nil {
			return nil, err
		}
		wrapped := generationsvc.WrapDeclarativeMediaOutput(mode, out)
		if len(result.Usage) > 0 {
			wrapped["usage"] = result.Usage
		}
		return wrapped, nil
	default:
		return nil, fmt.Errorf("声明式协议不支持生成模式 %s", mode)
	}
}

func (svc Service) finishDeclarativeMediaResult(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, mode string, refs []protocol.MediaReference) (map[string]interface{}, error) {
	if len(refs) == 0 {
		return nil, generationsvc.ErrProtocolResultNotReady
	}
	task := generationsvc.MediaTaskFromContext(ctx)
	if task != nil && strings.TrimSpace(task.MediaRecoveryJSON) == "" && generationsvc.DeclarativeMediaNeedsCheckpoint(mode, refs) {
		if err := generationsvc.SaveDeclarativeMediaCheckpoint(store, task, mode, refs); err != nil {
			return nil, &generationsvc.MediaRecoveryError{Stage: "checkpoint", Cause: err}
		}
	}
	tracked := task != nil && strings.TrimSpace(task.MediaRecoveryJSON) != ""
	if tracked {
		release := func() func() { return nil }()
		if execution, ok := ctx.Value(generationsvc.MediaExecutionTaskKey{}).(generationsvc.MediaExecution); ok && execution.Try != nil {
			release = execution.Try()
		}
		if release == nil {
			err := generationsvc.ErrMediaRecoveryBusy
			return nil, &generationsvc.MediaRecoveryError{Stage: "download", Retryable: true, Cause: err}
		}
		defer release()
	}
	items := make([]interface{}, 0, len(refs))
	for _, ref := range refs {
		item, err := svc.declarativeMediaItem(store, ctx, transport, ref)
		if err != nil {
			if tracked {
				return nil, &generationsvc.MediaRecoveryError{Stage: "download", Retryable: generationsvc.RetryableMediaDownload(err), Cause: err}
			}
			return nil, err
		}
		items = append(items, item)
	}
	return map[string]interface{}{"mode": mode, "images": items}, nil
}

func (svc Service) declarativeMediaItem(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, ref protocol.MediaReference) (map[string]interface{}, error) {
	task := generationsvc.MediaTaskFromContext(ctx)
	persistDirectly := task != nil && strings.TrimSpace(task.UserID) != "" && svc.deps.Storage.StoreGeneratedResourceFile != nil
	limit, limitErr := svc.generatedFileByteLimit(store)
	if limitErr != nil {
		return nil, limitErr
	}
	persistDataURL := func(raw string) (map[string]interface{}, error) {
		streamFile, mimeType, err := streamDataURLToTempFile(raw, ref.MIMEType, limit, "declarative-data-url")
		if err != nil {
			return nil, errors.New("生成结果内联数据无效或超过单文件大小限制")
		}
		defer streamFile.CloseAndRemove()
		mimeType = generationsvc.NormalizedMediaMimeType(kernel.FirstNonBlankRaw(mimeType, ref.MIMEType), streamFile.Head)
		return svc.persistDeclarativeMediaFile(ctx, store, task, mimeType, streamFile)
	}
	if data := strings.TrimSpace(ref.DataURL); data != "" {
		if !persistDirectly {
			return map[string]interface{}{"dataUrl": data, "url": data, "mimeType": ref.MIMEType}, nil
		}
		return persistDataURL(data)
	}
	rawURL := strings.TrimSpace(ref.URL)
	if rawURL == "" {
		return nil, errors.New("声明式协议返回的媒体缺少地址")
	}
	if data, mimeType, ok := generationsvc.MediaPayloadFromCheckpoint(task, rawURL); ok {
		if task == nil || strings.TrimSpace(task.UserID) == "" || svc.deps.Storage.StoreGeneratedResource == nil {
			return map[string]interface{}{"dataUrl": generationsvc.DataURL(mimeType, data), "url": rawURL, "mimeType": mimeType}, nil
		}
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("下载媒体超过单文件 %dMB 限制", limit>>20)
		}
		return svc.persistDeclarativeMediaItem(ctx, store, task, mimeType, data)
	}
	if strings.HasPrefix(rawURL, "data:") {
		if !persistDirectly {
			return map[string]interface{}{"dataUrl": rawURL, "url": rawURL, "mimeType": ref.MIMEType}, nil
		}
		return persistDataURL(rawURL)
	}
	if _, err := outbound.ValidateOutboundURL(rawURL); err != nil {
		return nil, err
	}
	startedAt := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	// 仅在结果 URL 与渠道 BaseURL 同源时附带渠道自定义头与鉴权凭据，
	// 严禁向第三方 S3/OSS/COS/CDN 预签名 URL 泄漏 APIKey 或破坏签名。
	if generationsvc.SameProtocolOrigin(rawURL, transport.BaseURL) {
		outbound.ApplyOutboundHeaders(req, transport.Headers)
		pcfg := channelsvc.ProtocolChannelConfig{APIKey: transport.APIKey, SecretKey: transport.SecretKey}
		if err := ApplyProtocolAuth(req, pcfg, protocol.ManifestAuth{}); err != nil {
			return nil, err
		}
	}
	resp, err := svc.httpClient(10 * time.Minute).Do(req)
	if err != nil {
		svc.emitDownloadLog(ctx, rawURL, startedAt, 0, nil, err)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("下载媒体失败 HTTP %d", resp.StatusCode)
		svc.emitDownloadLog(ctx, rawURL, startedAt, resp.StatusCode, nil, statusErr)
		return nil, statusErr
	}
	streamFile, streamErr := storagesvc.StreamToTempFile(resp.Body, limit, "declarative-media")
	if streamErr != nil {
		if errors.Is(streamErr, storagesvc.ErrMediaStreamLimitExceeded) {
			tooLarge := fmt.Errorf("下载媒体超过单文件 %dMB 限制", limit>>20)
			svc.emitDownloadLog(ctx, rawURL, startedAt, resp.StatusCode, nil, tooLarge)
			return nil, tooLarge
		}
		svc.emitDownloadLog(ctx, rawURL, startedAt, resp.StatusCode, nil, streamErr)
		return nil, streamErr
	}
	defer streamFile.CloseAndRemove()
	svc.emitDownloadLog(ctx, rawURL, startedAt, resp.StatusCode, nil, nil)
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" {
		mimeType = strings.TrimSpace(ref.MIMEType)
	}
	if mimeType == "" {
		mimeType = http.DetectContentType(streamFile.Head)
	}
	if persistDirectly {
		return svc.persistDeclarativeMediaFile(ctx, store, task, mimeType, streamFile)
	}
	if streamFile.Size > generationsvc.MaxProtocolResponseBytes {
		return nil, fmt.Errorf("下载媒体超过非流式预览 %dMB 限制", generationsvc.MaxProtocolResponseBytes>>20)
	}
	data, readErr := io.ReadAll(streamFile.File)
	if readErr != nil {
		return nil, readErr
	}
	dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
	return map[string]interface{}{"dataUrl": dataURL, "url": rawURL, "mimeType": mimeType, "bytes": len(data)}, nil
}

func (svc Service) persistDeclarativeMediaFile(ctx context.Context, store *gorm.DB, task *generationdto.Task, mimeType string, stream *storagesvc.MediaStreamFile) (map[string]interface{}, error) {
	ref, err := svc.storeTaskResultMediaFile(ctx, store, task, mimeType, stream, generationsvc.ResultMediaMeta{})
	if err != nil {
		return nil, err
	}
	item := map[string]interface{}{
		"url":      ref.Url,
		"mimeType": kernel.FirstNonBlankRaw(ref.MimeType, mimeType),
		"bytes":    ref.Bytes,
	}
	if item["bytes"] == int64(0) {
		item["bytes"] = stream.Size
	}
	if ref.StorageKey != "" {
		item["storageKey"] = ref.StorageKey
	}
	if ref.Width > 0 {
		item["width"] = ref.Width
	}
	if ref.Height > 0 {
		item["height"] = ref.Height
	}
	if ref.DurationMs > 0 {
		item["durationMs"] = ref.DurationMs
	}
	return item, nil
}

func (svc Service) persistDeclarativeMediaItem(ctx context.Context, store *gorm.DB, task *generationdto.Task, mimeType string, data []byte) (map[string]interface{}, error) {
	ref, err := svc.storeTaskResultMedia(ctx, store, task, mimeType, data, generationsvc.ResultMediaMeta{})
	if err != nil {
		return nil, err
	}
	item := map[string]interface{}{
		"url":      ref.Url,
		"mimeType": kernel.FirstNonBlankRaw(ref.MimeType, mimeType),
		"bytes":    ref.Bytes,
	}
	if item["bytes"] == int64(0) {
		item["bytes"] = len(data)
	}
	if ref.StorageKey != "" {
		item["storageKey"] = ref.StorageKey
	}
	if ref.Width > 0 {
		item["width"] = ref.Width
	}
	if ref.Height > 0 {
		item["height"] = ref.Height
	}
	if ref.DurationMs > 0 {
		item["durationMs"] = ref.DurationMs
	}
	return item, nil
}
