package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func (endpoints Endpoints) selectAIRequestChannel(user AuthUser, modelName string, channelID string) (channelsdto.ModelChannel, string, error) {
	if !endpoints.AiUseCases.UserCanUseRemoteModelChannel(user.Actor()) {
		return channelsdto.ModelChannel{}, "", fmt.Errorf("%s", "请先登录")
	}
	channel, err := endpoints.AiUseCases.SelectModelChannelForModel(modelName, channelID)
	if err != nil {
		return channel, "", err
	}
	if err := endpoints.AiUseCases.RequireAuthUserChannelAccess(user, channel.ID); err != nil {
		return channelsdto.ModelChannel{}, "", err
	}
	return channel, "", nil
}

func failAIChannelSelect(w http.ResponseWriter, err error, fallback string) {
	message := strings.TrimSpace(err.Error())
	switch message {
	case "请先登录", "缺少模型名称", "缺少模型渠道", "指定模型渠道不可用", "模型未开放", "当前用户组不可使用该渠道":
		httpx.Fail(w, message)
	default:
		httpx.Fail(w, fallback)
	}
}

func (endpoints Endpoints) AITTSVoices(w http.ResponseWriter, r *http.Request) {
	modelName := strings.TrimSpace(r.URL.Query().Get("model"))
	if modelName == "" {
		httpx.Fail(w, "缺少模型名称")
		return
	}
	endpoints.proxyAIGetRequest(w, r, "/tts/voices?model="+url.QueryEscape(modelName))
}

// aiVideoIDPattern 限定视频 ID 字符集；额外禁止 ".." 以杜绝路径穿越。
var aiVideoIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func validAIVideoID(id string) bool {
	return aiVideoIDPattern.MatchString(id) && !strings.Contains(id, "..")
}

// AIVideoContent 代理上游视频内容：ID 严格白名单 + PathEscape，且必须是当前登录用户自己的视频任务。
// 生产优先走 ResolveOwnedVideoTaskTarget，以任务权威 ProviderRequestID/ChannelID/ChannelKeyID 代理拉流，杜绝客户端伪造。
func (endpoints Endpoints) AIVideoContent(w http.ResponseWriter, r *http.Request, id string) {
	if !validAIVideoID(id) {
		httpx.FailWithStatus(w, http.StatusBadRequest, "视频 ID 无效")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if endpoints.ResolveOwnedVideoTaskTarget != nil {
		target, owned, err := endpoints.ResolveOwnedVideoTaskTarget(user.ID, id)
		if err != nil {
			slog.Warn("AI video ownership target resolve failed", "err", err)
			httpx.Fail(w, "AI 接口请求失败")
			return
		}
		if !owned {
			httpx.FailWithStatus(w, http.StatusNotFound, "视频不存在")
			return
		}
		providerID := kernel.FirstNonBlankRaw(strings.TrimSpace(target.ProviderRequestID), id)
		if !validAIVideoID(providerID) {
			httpx.FailWithStatus(w, http.StatusBadRequest, "视频 ID 无效")
			return
		}
		endpoints.proxyAIGetRequestWithTarget(w, r, "/videos/"+url.PathEscape(providerID)+"/content", &target)
		return
	}
	if endpoints.OwnsVideoTask == nil {
		slog.Error("AI video ownership checker is not configured")
		httpx.FailWithStatus(w, http.StatusInternalServerError, "视频归属校验未配置")
		return
	}
	owned, err := endpoints.OwnsVideoTask(user.ID, id)
	if err != nil {
		slog.Warn("AI video ownership check failed", "err", err)
		httpx.Fail(w, "AI 接口请求失败")
		return
	}
	if !owned {
		httpx.FailWithStatus(w, http.StatusNotFound, "视频不存在")
		return
	}
	endpoints.proxyAIGetRequest(w, r, "/videos/"+url.PathEscape(id)+"/content")
}

const (
	// AI 代理文本响应上限：TTS 语音列表等 JSON 响应不应无限缓冲。
	aiProxyTextResponseLimit = 32 << 20
	// AI 代理视频流上限：视频内容按流式转发，但必须设置硬上限，避免被上游拖垮。
	aiProxyVideoResponseLimit = 1 << 30
)

// aiProxyResponseHeaderAllowlist 仅透传安全响应头，禁止 Set-Cookie、hop-by-hop 等敏感头。
func aiProxyResponseHeaderAllowlist() []string {
	return []string{
		"Content-Type",
		"Content-Disposition",
		"Cache-Control",
		"Retry-After",
		"Accept-Ranges",
		"Content-Range",
		"ETag",
		"Last-Modified",
	}
}

func (endpoints Endpoints) proxyAIGetRequest(w http.ResponseWriter, r *http.Request, path string) {
	endpoints.proxyAIGetRequestWithTarget(w, r, path, nil)
}

func (endpoints Endpoints) proxyAIGetRequestWithTarget(w http.ResponseWriter, r *http.Request, path string, videoTarget *VideoProxyTarget) {
	startedAt := time.Now()
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	modelName := strings.TrimSpace(r.URL.Query().Get("model"))
	channelID := strings.TrimSpace(r.Header.Get("X-Model-Channel-ID"))
	pinnedKeyID := ""
	if videoTarget != nil {
		// 严格优先采用任务权威字段，禁止客户端通过 query/header 篡改视频拉流上游渠道或模型。
		if trimmedModel := strings.TrimSpace(videoTarget.ModelKey); trimmedModel != "" {
			modelName = trimmedModel
		}
		if trimmedChannel := strings.TrimSpace(videoTarget.ChannelID); trimmedChannel != "" {
			channelID = trimmedChannel
		}
		pinnedKeyID = strings.TrimSpace(videoTarget.ChannelKeyID)
	}
	if modelName == "" && channelID == "" {
		httpx.Fail(w, "缺少模型名称")
		return
	}
	var (
		channel       channelsdto.ModelChannel
		selectedKeyID string
		selectedMask  string
		err           error
	)
	if videoTarget != nil && channelID != "" && endpoints.AiUseCases.AcquireChannelRuntime != nil {
		if !endpoints.AiUseCases.UserCanUseRemoteModelChannel(user.Actor()) {
			httpx.Fail(w, "请先登录")
			return
		}
		if err := endpoints.AiUseCases.RequireAuthUserChannelAccess(user, channelID); err != nil {
			failAIChannelSelect(w, err, "AI 接口请求失败")
			return
		}
		rt, found, rtErr := endpoints.AiUseCases.AcquireChannelRuntime(r.Context(), channelID, channelssvc.KeySelectOptions{PinnedKeyID: pinnedKeyID})
		if rtErr != nil {
			slog.Warn("AI proxy acquire channel runtime failed", "channelId", channelID, "pinnedKeyId", pinnedKeyID, "err", rtErr)
			httpx.Fail(w, rtErr.Error())
			return
		}
		if !found {
			httpx.Fail(w, "指定模型渠道不可用")
			return
		}
		channel = channelssvc.ModelChannelFromRuntime(rt)
		selectedKeyID = rt.SelectedKeyID
		selectedMask = rt.SelectedKeyMasked
	} else {
		if modelName == "" {
			httpx.Fail(w, "缺少模型名称")
			return
		}
		channel, _, err = endpoints.selectAIRequestChannel(user, modelName, channelID)
		if err != nil {
			slog.Warn("AI proxy select channel failed", "model", modelName, "err", err)
			failAIChannelSelect(w, err, "AI 接口请求失败")
			return
		}
		if endpoints.AiUseCases.AcquireChannelRuntime != nil && strings.TrimSpace(channel.ID) != "" {
			rt, found, rtErr := endpoints.AiUseCases.AcquireChannelRuntime(r.Context(), channel.ID, channelssvc.KeySelectOptions{PinnedKeyID: pinnedKeyID})
			if rtErr != nil {
				slog.Warn("AI proxy acquire channel runtime failed", "channelId", channel.ID, "err", rtErr)
				httpx.Fail(w, rtErr.Error())
				return
			}
			if found {
				channel.APIKey = rt.APIKey
				selectedKeyID = rt.SelectedKeyID
				selectedMask = rt.SelectedKeyMasked
			}
		}
	}

	upstreamPath := resolveAIProxyPath(channel, modelName, path)
	method := http.MethodGet
	var body io.Reader
	if endpoints.IsMiniMaxTTSModelName(modelName) && strings.HasPrefix(path, "/tts/voices") {
		method = http.MethodPost
		upstreamPath = "/v1/get_voice"
		body = strings.NewReader(`{"voice_type":"system"}`)
	}
	targetURL := endpoints.resolveAIProxyURL(channel, modelName, upstreamPath)
	// 用户自定义渠道同样可能是内网地址：请求前统一做 URL 与 DNS/IP 校验，代理模式下按代理规则校验。
	if _, validateErr := outbound.ValidateOutboundURLWithProxy(targetURL, outbound.ProxyURLFor(targetURL)); validateErr != nil {
		slog.Warn("AI proxy reject upstream", "url", logssvc.RedactLogURL(targetURL), "err", logssvc.RedactLogURL(validateErr.Error()))
		httpx.Fail(w, "AI 接口请求失败")
		return
	}
	request, err := http.NewRequest(method, targetURL, body)
	if err != nil {
		httpx.Fail(w, "AI 接口请求失败")
		return
	}
	if err := endpoints.AiUseCases.ApplyChannelModelOutboundAuth(request, channel, modelName); err != nil {
		httpx.Fail(w, err.Error())
		return
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	replyCtx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	endpoints.copyAIResponse(w, request.WithContext(replyCtx), channel, apiLogContext{
		Context:          replyCtx,
		StartedAt:        startedAt,
		Endpoint:         path,
		Method:           method,
		UpstreamURL:      targetURL,
		Model:            modelName,
		Channel:          channel,
		ChannelKeyID:     selectedKeyID,
		ChannelKeyMasked: selectedMask,
		UserID:           user.ID,
		UserDisplayName:  user.Username,
		RequestBody:      summarizeQueryParams(r.URL.Query()),
	}, nil)
}

type apiLogContext struct {
	Context          context.Context
	StartedAt        time.Time
	Endpoint         string
	Method           string
	UpstreamURL      string
	Model            string
	Channel          channelsdto.ModelChannel
	ChannelKeyID     string
	ChannelKeyMasked string
	UserID           string
	UserDisplayName  string
	RequestBody      string
	BillingOrderID   string
	Capability       string
	Protocol         logsdto.APICallProtocol
}

func (endpoints Endpoints) copyAIResponse(w http.ResponseWriter, request *http.Request, channel channelsdto.ModelChannel, logCtx apiLogContext, onFailure func()) string {
	if strings.TrimSpace(logCtx.UpstreamURL) == "" && request != nil && request.URL != nil {
		logCtx.UpstreamURL = request.URL.String()
	}
	response, err := endpoints.AiUseCases.HTTPClientForChannel(channel).Do(request)
	if err != nil {
		safeErr := logssvc.RedactLogURL(err.Error())
		slog.Warn("AI proxy request failed", "url", logssvc.RedactLogURL(request.URL.String()), "err", safeErr)
		if onFailure != nil {
			onFailure()
		}
		endpoints.saveAPIProxyLog(logCtx, 0, "", safeErr)
		httpx.Fail(w, "AI 接口请求失败")
		return ""
	}
	defer response.Body.Close()

	// 写响应头前统一检查上游状态；3xx 也不再当作成功透传。
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 256*1024))
		// AI 代理错误日志只记录脱敏截断摘要，禁止输出请求体或上游原文。
		slog.Warn("AI upstream error", "url", logssvc.RedactLogURL(request.URL.String()), "status", response.StatusCode, "bodyBytes", len(payload), "summary", sanitizeUpstreamLogSnippet(payload))
		if endpoints.AiUseCases.RecordUpstreamFailureWithKey != nil && strings.TrimSpace(channel.ID) != "" {
			endpoints.AiUseCases.RecordUpstreamFailureWithKey(
				kernel.EnsureContext(logCtx.Context),
				channel.ID,
				"",
				logCtx.ChannelKeyID,
				response.StatusCode,
				strings.TrimSpace(string(payload)),
				parseProxyRetryAfter(response.Header.Get("Retry-After")),
			)
		}
		if onFailure != nil {
			onFailure()
		}
		endpoints.saveAPIProxyLog(logCtx, response.StatusCode, string(payload), strings.TrimSpace(string(payload)))
		message := kernel.FirstNonEmpty(
			endpoints.TokenDanceRecoveryMessage(response.Header.Get("TokenDance-Recovery-Action")),
			readUpstreamAIErrorMessage(payload, response.StatusCode),
		)
		httpx.Fail(w, message)
		return ""
	}

	contentType := strings.ToLower(strings.TrimSpace(response.Header.Get("Content-Type")))
	mediaType, _, _ := mime.ParseMediaType(contentType)
	isVideo := strings.HasPrefix(mediaType, "video/")
	videoRequest := isVideoContentEndpoint(logCtx.Endpoint)
	if videoRequest && !isVideo {
		// 视频内容端点只接受明确的 video/* 响应，拒绝 octet-stream 等无法判定类型的内容。
		if onFailure != nil {
			onFailure()
		}
		endpoints.saveAPIProxyLog(logCtx, response.StatusCode, "", "AI 视频上游返回非视频内容类型")
		httpx.FailWithStatus(w, http.StatusBadGateway, "AI 上游返回非视频响应")
		return ""
	}
	if isVideo {
		// 视频流必须在写响应头前确认大小：缺少 Content-Length（chunked/未知大小）拒绝，超上限返回 413。
		lengthRaw := strings.TrimSpace(response.Header.Get("Content-Length"))
		if lengthRaw == "" {
			if onFailure != nil {
				onFailure()
			}
			endpoints.saveAPIProxyLog(logCtx, response.StatusCode, "", "AI 视频上游响应缺少 Content-Length")
			httpx.FailWithStatus(w, http.StatusBadGateway, "AI 上游视频响应缺少有效大小")
			return ""
		}
		contentLength, parseErr := strconv.ParseInt(lengthRaw, 10, 64)
		if parseErr != nil || contentLength < 0 {
			if onFailure != nil {
				onFailure()
			}
			endpoints.saveAPIProxyLog(logCtx, response.StatusCode, "", "AI 视频上游响应 Content-Length 无效")
			httpx.FailWithStatus(w, http.StatusBadGateway, "AI 上游视频响应缺少有效大小")
			return ""
		}
		if contentLength > aiProxyVideoResponseLimit {
			if onFailure != nil {
				onFailure()
			}
			endpoints.saveAPIProxyLog(logCtx, response.StatusCode, "", "AI 视频响应超过大小上限")
			httpx.FailWithStatus(w, http.StatusRequestEntityTooLarge, "AI 视频响应超过大小上限")
			return ""
		}
		// 视频内容走流式转发：不复制上游 Content-Length，交给 net/http 重新分块，并施加总大小上限。
		copyAIResponseHeaders(w, response.Header)
		w.Header().Del("Content-Length")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(response.StatusCode)
		responseBody, copyErr := copyAIResponseBody(w, response.Body, false, aiProxyVideoResponseLimit)
		if copyErr != nil {
			// 响应头已发出，必须中止底层连接让客户端感知响应截断，而不是看似完整结束。
			abortAIResponse(w)
			endpoints.saveAPIProxyLog(logCtx, response.StatusCode, responseBody, copyErr.Error())
			return responseBody
		}
		endpoints.saveAPIProxyLog(logCtx, response.StatusCode, responseBody, "")
		return responseBody
	}
	// 非视频响应（如 TTS 语音列表）有界读取后重新计算 Content-Length，避免透传上游长度。
	payload, readErr := io.ReadAll(io.LimitReader(response.Body, aiProxyTextResponseLimit+1))
	if readErr != nil {
		if onFailure != nil {
			onFailure()
		}
		endpoints.saveAPIProxyLog(logCtx, response.StatusCode, "", readErr.Error())
		httpx.Fail(w, "AI 接口请求失败")
		return ""
	}
	if len(payload) > aiProxyTextResponseLimit {
		if onFailure != nil {
			onFailure()
		}
		endpoints.saveAPIProxyLog(logCtx, response.StatusCode, "", "AI 接口响应超过大小上限")
		httpx.Fail(w, "AI 接口响应过大")
		return ""
	}
	copyAIResponseHeaders(w, response.Header)
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(payload)
	endpoints.saveAPIProxyLog(logCtx, response.StatusCode, string(payload), "")
	return string(payload)
}

// isVideoContentEndpoint 判断代理路径是否为视频内容下载端点。
func isVideoContentEndpoint(endpoint string) bool {
	path := strings.TrimSpace(endpoint)
	return strings.HasPrefix(path, "/videos/") && strings.HasSuffix(path, "/content")
}

// abortAIResponse 在已写响应头后发生流式错误时中止底层连接，避免客户端把截断响应当作完整 200。
func abortAIResponse(w http.ResponseWriter) {
	if hijacker, ok := w.(http.Hijacker); ok {
		conn, rw, err := hijacker.Hijack()
		if err == nil {
			if rw != nil {
				_ = rw.Flush()
			}
			_ = conn.Close()
		}
	}
}

// copyAIResponseHeaders 只复制白名单响应头，禁止上游 Set-Cookie 与逐跳头污染同源响应。
func copyAIResponseHeaders(w http.ResponseWriter, upstream http.Header) {
	for _, name := range aiProxyResponseHeaderAllowlist() {
		values := upstream.Values(name)
		if len(values) == 0 {
			continue
		}
		w.Header()[textproto.CanonicalMIMEHeaderKey(name)] = append([]string(nil), values...)
	}
}

func copyAIResponseBody(w http.ResponseWriter, body io.Reader, capture bool, maxBytes int64) (string, error) {
	flusher, canFlush := w.(http.Flusher)
	buffer := make([]byte, 32*1024)
	var logBuffer strings.Builder
	var total int64
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			total += int64(n)
			if maxBytes > 0 && total > maxBytes {
				return logBuffer.String(), errors.New("AI 接口流式响应超过大小上限")
			}
			if _, writeErr := w.Write(buffer[:n]); writeErr != nil {
				return logBuffer.String(), writeErr
			}
			if capture && logBuffer.Len() < 64*1024 {
				_, _ = logBuffer.Write(buffer[:min(n, 64*1024-logBuffer.Len())])
			}
			if canFlush {
				flusher.Flush()
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return logBuffer.String(), nil
			}
			return logBuffer.String(), err
		}
	}
}

func (endpoints Endpoints) saveAPIProxyLog(entry apiLogContext, statusCode int, responseBody string, errorMessage string, requestKinds ...string) {
	if entry.StartedAt.IsZero() {
		entry.StartedAt = time.Now()
	}
	proto := entry.Protocol
	if proto.ProtocolPluginID == "" && proto.ProtocolProviderID == "" {
		if endpoints.AiUseCases.ResolveChannelModelProtocol != nil {
			proto = endpoints.AiUseCases.ResolveChannelModelProtocol(entry.Channel, entry.Model)
		}
		if proto.ProtocolPluginID == "" && proto.ProtocolProviderID == "" {
			if endpoints.AiUseCases.IsGeminiChannel != nil && endpoints.AiUseCases.IsGeminiChannel(entry.Channel) {
				proto.ProtocolProviderID = "google-gemini-generate-content"
			} else if apiFormat := strings.TrimSpace(entry.Channel.APIFormat); apiFormat != "" {
				switch strings.ToLower(apiFormat) {
				case "openai":
					proto.ProtocolProviderID = "openai-chat-completions"
				case "gemini":
					proto.ProtocolProviderID = "google-gemini-generate-content"
				default:
					proto.ProtocolProviderID = apiFormat
				}
			}
		}
	}
	meta := logssvc.ProviderAnalyticsMeta{
		UserID:           entry.UserID,
		UserDisplayName:  entry.UserDisplayName,
		Model:            entry.Model,
		ChannelID:        entry.Channel.ID,
		ChannelName:      entry.Channel.Name,
		ChannelKeyID:     entry.ChannelKeyID,
		ChannelKeyMasked: entry.ChannelKeyMasked,
		BillingOrderID:   entry.BillingOrderID,
		Capability:       entry.Capability,
		APICallProtocol:  proto,
	}
	if endpoints.AiUseCases.IsGeminiChannel != nil && endpoints.AiUseCases.IsGeminiChannel(entry.Channel) {
		if entry.Endpoint == "/images/generations" || entry.Endpoint == "/images/edits" || entry.Endpoint == "/audio/speech" {
			responseBody = "[redacted Gemini media response]"
		} else if strings.TrimSpace(responseBody) != "" {
			responseBody = summarizeAIRequest([]byte(responseBody), "application/json")
		}
	}
	requestKind := "create"
	if len(requestKinds) > 0 && strings.TrimSpace(requestKinds[0]) != "" {
		requestKind = strings.TrimSpace(requestKinds[0])
	}
	// entry.Context 正常情况下来自请求；直接调用测试未传时使用带值载体，不执行额外 I/O。
	ctx := kernel.EnsureContext(entry.Context)
	endpoints.AiUseCases.LogUpstreamCall(endpoints.AiUseCases.WithProviderAnalytics(ctx, meta), logsdto.ApiCallLog{
		APICallProtocol:  proto,
		UserID:           entry.UserID,
		Source:           "proxy",
		Path:             entry.Endpoint,
		Method:           entry.Method,
		UpstreamURL:      logssvc.RedactLogURL(entry.UpstreamURL),
		Model:            entry.Model,
		ChannelID:        entry.Channel.ID,
		ChannelKeyID:     entry.ChannelKeyID,
		ChannelKeyMasked: entry.ChannelKeyMasked,
		Capability:       entry.Capability,
		BillingOrderID:   entry.BillingOrderID,
		RequestKind:      requestKind,
		StatusCode:       statusCode,
		DurationMs:       time.Since(entry.StartedAt).Milliseconds(),
		RequestBody:      entry.RequestBody,
		ResponseBody:     responseBody,
		Error:            logssvc.RedactLogText(errorMessage),
		Billable:         false,
	})
}

func summarizeAIRequest(body []byte, contentType string, redactVideoFrames ...bool) string {
	if strings.HasPrefix(contentType, "multipart/form-data") {
		return summarizeMultipartAIRequest(body, contentType)
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err == nil {
		redactLargeImages(&payload, len(redactVideoFrames) > 0 && redactVideoFrames[0])
		if encoded, err := json.MarshalIndent(payload, "", "  "); err == nil {
			return string(encoded)
		}
	}
	return string(body)
}

func summarizeQueryParams(values map[string][]string) string {
	if len(values) == 0 {
		return ""
	}
	encoded, _ := json.MarshalIndent(values, "", "  ")
	return string(encoded)
}

type multipartAISummary struct {
	Fields map[string][]string `json:"fields"`
	Files  []multipartAIFile   `json:"files"`
}

type multipartAIFile struct {
	Field       string `json:"field"`
	Filename    string `json:"filename"`
	Size        int64  `json:"size"`
	ContentType string `json:"contentType"`
}

func summarizeMultipartAIRequest(body []byte, contentType string) string {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(32 << 20)
	if err != nil {
		return ""
	}
	defer form.RemoveAll()
	summary := multipartAISummary{Fields: form.Value, Files: []multipartAIFile{}}
	for field, headers := range form.File {
		for _, header := range headers {
			summary.Files = append(summary.Files, multipartAIFile{
				Field: field, Filename: header.Filename, Size: header.Size, ContentType: header.Header.Get("Content-Type"),
			})
		}
	}
	encoded, _ := json.MarshalIndent(summary, "", "  ")
	return string(encoded)
}

func readUpstreamAIErrorMessage(body []byte, statusCode int) string {
	var payload struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg     string `json:"msg"`
		Message string `json:"message"`
	}
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil {
		if payload.Error != nil && strings.TrimSpace(payload.Error.Message) != "" {
			return payload.Error.Message
		}
		if strings.TrimSpace(payload.Msg) != "" {
			return payload.Msg
		}
		if strings.TrimSpace(payload.Message) != "" {
			return payload.Message
		}
	}
	if statusCode > 0 {
		return fmt.Sprintf("AI 接口请求失败：%d", statusCode)
	}
	return "AI 接口请求失败"
}

func redactLargeImages(value *any, redactVideoFrames bool) {
	switch typed := (*value).(type) {
	case map[string]any:
		if redactVideoFrames {
			if inline, ok := typed["inlineData"].(map[string]any); ok {
				mimeType, _ := inline["mimeType"].(string)
				if data, ok := inline["data"].(string); ok && strings.HasPrefix(mimeType, "image/") {
					inline["data"] = fmt.Sprintf("[redacted media/string len=%d]", len(data))
				}
			}
		}
		for key, item := range typed {
			if text, ok := item.(string); ok && (strings.HasPrefix(text, "data:image/") || strings.HasPrefix(text, "data:video/") || strings.HasPrefix(text, "data:audio/") || len(text) > 2048 && looksLikeBase64(text)) {
				typed[key] = fmt.Sprintf("[redacted media/string len=%d]", len(text))
				continue
			}
			redactLargeImages(&item, redactVideoFrames)
			typed[key] = item
		}
	case []any:
		for index, item := range typed {
			redactLargeImages(&item, redactVideoFrames)
			typed[index] = item
		}
	}
}

func looksLikeBase64(value string) bool {
	for _, char := range value[:min(len(value), 200)] {
		if !(char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '+' || char == '/' || char == '=') {
			return false
		}
	}
	return true
}

func (endpoints Endpoints) resolveAIProxyURL(channel channelsdto.ModelChannel, modelName string, path string) string {
	_ = modelName
	return endpoints.AiUseCases.BuildModelChannelURL(channel, path)
}

func resolveAIProxyPath(channel channelsdto.ModelChannel, modelName string, path string) string {
	_ = channel
	_ = modelName
	return path
}

var upstreamSecretPattern = regexp.MustCompile(`(?i)(bearer\s+[A-Za-z0-9._~+/=-]{8,}|sk-[A-Za-z0-9_-]{8,}|"(?:api[_-]?key|authorization|token|secret)"\s*:\s*"[^"]*")`)

// parseProxyRetryAfter 解析上游响应头 Retry-After（秒数或 HTTP 日期），用于代理失败上报熔断窗口。
func parseProxyRetryAfter(raw string) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	if secs, err := strconv.Atoi(trimmed); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if ts, err := http.ParseTime(trimmed); err == nil {
		if d := time.Until(ts); d > 0 {
			return d
		}
	}
	return 0
}

// sanitizeUpstreamLogSnippet 把上游错误响应裁剪为短摘要并脱敏常见凭据模式。
func sanitizeUpstreamLogSnippet(payload []byte) string {
	text := strings.Join(strings.Fields(string(payload)), " ")
	text = upstreamSecretPattern.ReplaceAllString(text, "[redacted]")
	runes := []rune(text)
	const limit = 160
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}
