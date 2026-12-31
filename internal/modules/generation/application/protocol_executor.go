package application

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
)

const (
	requestKindCreate   = "create"
	requestKindDownload = "download"
)

func (svc Service) httpClient(timeout time.Duration) HTTPDoer {
	if svc.deps.Runtime.Pool != nil {
		return svc.deps.Runtime.Pool.OutboundHTTPClient(timeout)
	}
	return outbound.NewPool().OutboundHTTPClient(timeout)
}

// executeProtocolRequest 声明式协议出站 HTTP：JSON、表单、multipart 与二进制请求体。
func (svc Service) executeProtocolRequest(store *gorm.DB, ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec) ([]byte, error) {
	data, _, err := svc.executeProtocolBinaryRequest(store, ctx, cfg, spec)
	return data, err
}

func (svc Service) executeProtocolBinaryRequest(store *gorm.DB, ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec) ([]byte, string, error) {
	return svc.executeProtocolBinaryRequestWithConsumer(store, ctx, cfg, spec, nil)
}

func (svc Service) emitProtocolCallLog(ctx context.Context, spec protocol.RequestSpec, method, upstreamURL string, startedAt time.Time, firstTokenMs int64, statusCode int, responseBody []byte, err error) {
	requestKind := generationsvc.ProviderRequestKindFromContext(ctx)
	if requestKind == "" {
		requestKind = logssvc.ApiCallRequestKindFromMethod(method)
	}
	meta := logssvc.ProviderAnalyticsFromContext(ctx)
	logSource := kernel.FirstNonBlankRaw(generationsvc.ProviderLogSourceFromContext(ctx), "backend-task")
	call := generationdto.TaskLogEntry{
		UserID:             meta.UserID,
		TaskID:             meta.TaskID,
		TraceID:            meta.TraceID,
		RequestID:          meta.RequestID,
		BillingOrderID:     meta.BillingOrderID,
		Source:             logSource,
		Path:               strings.TrimSpace(spec.Path),
		Method:             method,
		RequestKind:        requestKind,
		Model:              meta.Model,
		ChannelID:          meta.ChannelID,
		ChannelName:        meta.ChannelName,
		ChannelKeyID:       meta.ChannelKeyID,
		ChannelKeyMasked:   meta.ChannelKeyMasked,
		Capability:         meta.Capability,
		StatusCode:         statusCode,
		DurationMs:         time.Since(startedAt).Milliseconds(),
		FirstTokenMs:       firstTokenMs,
		RequestBody:        logssvc.SummarizeAPICallRequestBody(spec.Body),
		ResponseBody:       logssvc.SummarizeAPICallResponseBody(responseBody),
		UpstreamURL:        upstreamURL,
		RequestContentType: strings.TrimSpace(spec.ContentType),
		// 只有调用方明确识别为生成请求的 POST 才标记可计费；日志写入层不再按 Source 猜测。
		Billable: logssvc.ProviderRequestIsBillable(method, requestKind),
		RouteRun: meta.RouteRun,
	}
	if err != nil {
		call.Error = err.Error()
		if statusCode == 0 {
			var httpErr generationsvc.ProtocolHTTPStatusError
			if errors.As(err, &httpErr) {
				call.StatusCode = httpErr.StatusCode
			}
		}
	}
	if tracker := directDispatchFromContext(ctx); tracker != nil {
		tracker.markLogged()
	}
	if svc.deps.Logs.LogUpstreamCall != nil {
		svc.deps.Logs.LogUpstreamCall(ctx, call)
	}
}

// executeProtocolBinaryRequestWithConsumer 在读取成功响应时把每个片段交给 consume。
// 文本 SSE 必须在响应结束前看到增量；consume 为 nil 时仍一次性读完整响应。
func (svc Service) executeProtocolBinaryRequestWithConsumer(store *gorm.DB, ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec, consume func(string, []byte)) ([]byte, string, error) {
	startedAt := time.Now()
	var firstTokenMs atomic.Int64
	var firstTokenOnce sync.Once
	wrappedConsume := consume
	if consume != nil {
		wrappedConsume = func(eventName string, payload []byte) {
			if len(payload) > 0 {
				firstTokenOnce.Do(func() {
					elapsed := time.Since(startedAt).Milliseconds()
					if elapsed <= 0 {
						elapsed = 1
					}
					firstTokenMs.Store(elapsed)
				})
			}
			consume(eventName, payload)
		}
	}
	requestKind := generationsvc.ProviderRequestKindFromContext(ctx)
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	upstreamURL := ""
	emit := func(statusCode int, responseBody []byte, err error) {
		svc.emitProtocolCallLog(ctx, spec, method, upstreamURL, startedAt, firstTokenMs.Load(), statusCode, responseBody, err)
	}
	if err := spec.Validate(); err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	prepared, err := svc.prepareProtocolRequestBody(ctx, cfg, spec)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	defer prepared.cleanup()
	requestURL, err := generationsvc.ProtocolRequestURL(cfg.BaseURL, spec)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	upstreamURL = requestURL
	if _, err := outbound.ValidateOutboundURL(requestURL); err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, method, requestURL, prepared.reader)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	if prepared.contentLength > 0 {
		req.ContentLength = prepared.contentLength
	}
	if prepared.contentType != "" {
		req.Header.Set("Content-Type", prepared.contentType)
	}
	for name, value := range spec.Headers {
		req.Header.Set(name, value)
	}
	outbound.ApplyOutboundHeaders(req, cfg.Headers)
	if err := protocol.ApplyManifestAuth(req, cfg.APIKey, spec.Auth, time.Now().UTC()); err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	if consume != nil {
		req.Header.Set("Accept", "text/event-stream")
	}
	if requestKind == requestKindCreate {
		// 仅在 spec.Validate / prepareProtocolRequestBody / ValidateOutboundURL / ApplyProtocolAuth 全部通过后、
		// 真正发包前一行才持久化 sending；写状态失败或失租立即中止，绝不继续请求上游，
		// 也避免前置校验失败把任务误锁进 sending。
		if err := svc.ensureProviderDispatchSending(store, ctx); err != nil {
			emit(0, nil, err)
			return nil, "", err
		}
		if tracker := directDispatchFromContext(ctx); tracker != nil {
			if err := tracker.markSending(); err != nil {
				emit(0, nil, err)
				return nil, "", err
			}
		}
	}
	resp, err := svc.httpClient(10 * time.Minute).Do(req)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	var data []byte
	var readErr error
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && wrappedConsume != nil {
		data, readErr = generationsvc.ReadProtocolResponseChunks(resp.Body, ct, wrappedConsume)
	} else {
		data, readErr = generationsvc.ReadLimitedProtocolBody(resp.Body)
	}
	if readErr != nil {
		emit(resp.StatusCode, data, readErr)
		return nil, "", readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := generationsvc.ProtocolHTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       string(data),
			RetryAfter: generationsvc.ParseProtocolRetryAfter(resp.Header.Get("Retry-After")),
		}
		emit(resp.StatusCode, data, statusErr)
		if requestKind == requestKindCreate {
			if tracker := directDispatchFromContext(ctx); tracker != nil {
				tracker.recordHTTPStatus(resp.StatusCode)
			}
		}
		if requestKind == requestKindCreate && isDefinitiveProviderRejection(statusErr) {
			// 上游明确 4xx 业务拒绝才回退未发送；失租返回冲突，旧代次不得继续切线/退款/写终态。
			if rejectErr := svc.markProviderDispatchRejected(store, ctx); rejectErr != nil {
				return nil, "", rejectErr
			}
		}
		return nil, "", statusErr
	}
	emit(resp.StatusCode, data, nil)
	return data, ct, nil
}

// emitDownloadLog 记录 GET 媒体下载（参考素材 / 结果文件）。
func (svc Service) emitDownloadLog(ctx context.Context, rawURL string, startedAt time.Time, statusCode int, responseBody []byte, err error) {
	endpoint := rawURL
	if parsed, parseErr := url.Parse(rawURL); parseErr == nil && parsed.Path != "" {
		endpoint = parsed.Path
	}
	entry := generationdto.TaskLogEntry{
		Source:       kernel.FirstNonBlankRaw(generationsvc.ProviderLogSourceFromContext(ctx), "backend-task"),
		Path:         endpoint,
		Method:       http.MethodGet,
		RequestKind:  requestKindDownload,
		StatusCode:   statusCode,
		DurationMs:   time.Since(startedAt).Milliseconds(),
		ResponseBody: logssvc.SummarizeAPICallResponseBody(responseBody),
		UpstreamURL:  rawURL,
		Billable:     false,
	}
	if err != nil {
		entry.Error = err.Error()
	}
	if svc.deps.Logs.LogUpstreamCall != nil {
		svc.deps.Logs.LogUpstreamCall(ctx, entry)
	}
}
