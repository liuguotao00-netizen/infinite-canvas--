package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsservice "mfncanvas/internal/modules/channels/service"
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

func (svc Service) emitProtocolCallLog(ctx context.Context, spec protocol.RequestSpec, method, upstreamURL string, startedAt time.Time, statusCode int, responseBody []byte, err error) {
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
		Capability:         meta.Capability,
		StatusCode:         statusCode,
		DurationMs:         time.Since(startedAt).Milliseconds(),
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
	requestKind := generationsvc.ProviderRequestKindFromContext(ctx)
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	upstreamURL := ""
	emit := func(statusCode int, responseBody []byte, err error) {
		svc.emitProtocolCallLog(ctx, spec, method, upstreamURL, startedAt, statusCode, responseBody, err)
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
	pcfg := channelsservice.ProtocolChannelConfig{APIKey: cfg.APIKey, SecretKey: cfg.SecretKey}
	if err := ApplyProtocolAuth(req, pcfg, spec.Auth); err != nil {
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
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && consume != nil {
		data, readErr = generationsvc.ReadProtocolResponseChunks(resp.Body, ct, consume)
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

// ApplyProtocolAuth 按插件声明写入鉴权头/查询参数；渠道代理与生成出站共用唯一实现。
func ApplyProtocolAuth(req *http.Request, config channelsservice.ProtocolChannelConfig, auth protocol.ManifestAuth) error {
	typeName := strings.ToLower(strings.TrimSpace(auth.Type))
	if typeName == "" {
		if key := strings.TrimSpace(config.APIKey); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		return nil
	}
	credential := generationsvc.ProtocolCredentialField(config, auth.Field)
	defaultString := func(value, fallback string) string {
		if strings.TrimSpace(value) == "" {
			return fallback
		}
		return strings.TrimSpace(value)
	}
	switch typeName {
	case "none":
		return nil
	case "bearer":
		header := defaultString(auth.Header, "Authorization")
		prefix := auth.Prefix
		if prefix == "" {
			prefix = "Bearer "
		}
		req.Header.Set(header, prefix+credential)
		return nil
	case "header", "api-key", "apikey":
		header := strings.TrimSpace(auth.Header)
		if header == "" {
			return errors.New("插件 header 鉴权缺少 header 名称")
		}
		req.Header.Set(header, auth.Prefix+credential)
		return nil
	case "query":
		name := defaultString(auth.Query, strings.TrimSpace(auth.Field))
		if name == "" {
			return errors.New("插件 query 鉴权缺少参数名")
		}
		query := req.URL.Query()
		query.Set(name, auth.Prefix+credential)
		req.URL.RawQuery = query.Encode()
		return nil
	case "basic":
		username := auth.Username
		if username == "" {
			username = credential
		}
		password := generationsvc.ProtocolCredentialField(config, auth.SecretField)
		req.SetBasicAuth(username, password)
		return nil
	case "anthropic":
		req.Header.Set(defaultString(auth.Header, "x-api-key"), credential)
		if req.Header.Get("anthropic-version") == "" {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
		return nil
	case "google-api-key", "gemini":
		req.Header.Set(defaultString(auth.Header, "x-goog-api-key"), credential)
		return nil
	case "volcengine-v4":
		secret := generationsvc.ProtocolCredentialField(config, auth.SecretField)
		return generationsvc.SignProtocolVolcengineV4(req, credential, secret, defaultString(auth.Region, "cn-north-1"), strings.TrimSpace(auth.Service), time.Now().UTC())
	case "aws-sigv4":
		secret := generationsvc.ProtocolCredentialField(config, auth.SecretField)
		return signProtocolAWSV4(req, credential, secret, auth)
	case "tc3":
		secret := generationsvc.ProtocolCredentialField(config, auth.SecretField)
		return signProtocolTC3(req, credential, secret, auth)
	default:
		return fmt.Errorf("插件声明了尚未启用的鉴权驱动 %s", auth.Type)
	}
}

func signProtocolAWSV4(req *http.Request, accessKey, secretKey string, auth protocol.ManifestAuth) error {
	if strings.TrimSpace(accessKey) == "" || strings.TrimSpace(secretKey) == "" {
		return errors.New("AWS SigV4 鉴权需要 Access Key ID 和 Secret Access Key")
	}
	serviceName := strings.TrimSpace(auth.Service)
	if serviceName == "" {
		serviceName = "bedrock"
	}
	region := strings.TrimSpace(auth.Region)
	if region == "" {
		parts := strings.Split(strings.ToLower(req.URL.Hostname()), ".")
		for index, part := range parts {
			if strings.HasPrefix(part, serviceName) && index+1 < len(parts) {
				region = parts[index+1]
				break
			}
		}
	}
	if region == "" {
		return errors.New("AWS SigV4 鉴权无法从 Base URL 推断 region，请使用包含区域的 Bedrock Runtime 地址")
	}
	payload, err := generationsvc.ProtocolRequestPayload(req)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := generationsvc.ProtocolSHA256Hex(payload)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	canonicalHeaders, signedHeaders := generationsvc.ProtocolCanonicalHeaders(req)
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonicalRequest := strings.Join([]string{
		req.Method, path, req.URL.Query().Encode(), canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")
	scope := strings.Join([]string{dateStamp, region, serviceName, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, generationsvc.ProtocolSHA256Hex([]byte(canonicalRequest))}, "\n")
	dateKey := generationsvc.ProtocolHMAC([]byte("AWS4"+secretKey), dateStamp)
	regionKey := generationsvc.ProtocolHMAC(dateKey, region)
	serviceKey := generationsvc.ProtocolHMAC(regionKey, serviceName)
	signingKey := generationsvc.ProtocolHMAC(serviceKey, "aws4_request")
	signature := fmt.Sprintf("%x", generationsvc.ProtocolHMAC(signingKey, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", accessKey, scope, signedHeaders, signature))
	return nil
}

func signProtocolTC3(req *http.Request, secretID, secretKey string, auth protocol.ManifestAuth) error {
	if strings.TrimSpace(secretID) == "" || strings.TrimSpace(secretKey) == "" {
		return errors.New("腾讯云 TC3 鉴权需要 SecretId 和 SecretKey")
	}
	serviceName := strings.TrimSpace(auth.Service)
	if serviceName == "" {
		serviceName = "hunyuan"
	}
	payload, err := generationsvc.ProtocolRequestPayload(req)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	timestamp := now.Unix()
	dateStamp := now.Format("2006-01-02")
	contentType := strings.TrimSpace(req.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = "application/json"
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-TC-Timestamp", fmt.Sprintf("%d", timestamp))
	if region := strings.TrimSpace(auth.Region); region != "" {
		req.Header.Set("X-TC-Region", region)
	}
	canonicalHeaders := "content-type:" + strings.ToLower(contentType) + "\n" + "host:" + strings.ToLower(req.URL.Host) + "\n"
	signedHeaders := "content-type;host"
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonicalRequest := strings.Join([]string{req.Method, path, req.URL.Query().Encode(), canonicalHeaders, signedHeaders, generationsvc.ProtocolSHA256Hex(payload)}, "\n")
	scope := dateStamp + "/" + serviceName + "/tc3_request"
	stringToSign := strings.Join([]string{"TC3-HMAC-SHA256", fmt.Sprintf("%d", timestamp), scope, generationsvc.ProtocolSHA256Hex([]byte(canonicalRequest))}, "\n")
	secretDate := generationsvc.ProtocolHMAC([]byte("TC3"+secretKey), dateStamp)
	secretService := generationsvc.ProtocolHMAC(secretDate, serviceName)
	secretSigning := generationsvc.ProtocolHMAC(secretService, "tc3_request")
	signature := fmt.Sprintf("%x", generationsvc.ProtocolHMAC(secretSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", secretID, scope, signedHeaders, signature))
	return nil
}
