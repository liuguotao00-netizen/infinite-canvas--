package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/volcengine/volc-sdk-golang/base"
	"gorm.io/gorm"

	channelsservice "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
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

// executeProtocolBinaryRequestWithConsumer 在读取成功响应时把每个片段交给 consume。
// 文本 SSE 必须在响应结束前看到增量；consume 为 nil 时仍一次性读完整响应。
func (svc Service) executeProtocolBinaryRequestWithConsumer(store *gorm.DB, ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec, consume func(string, []byte)) ([]byte, string, error) {
	startedAt := time.Now()
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	requestBodyText := logssvc.SummarizeAPICallRequestBody(spec.Body)
	upstreamURL := ""
	emit := func(statusCode int, responseBody []byte, err error) {
		requestKind := generationsvc.ProviderRequestKindFromContext(ctx)
		if requestKind == "" {
			requestKind = logssvc.ApiCallRequestKindFromMethod(method)
		}
		call := generationdto.TaskLogEntry{
			Source:             "backend-task",
			Path:               strings.TrimSpace(spec.Path),
			Method:             method,
			RequestKind:        requestKind,
			StatusCode:         statusCode,
			DurationMs:         time.Since(startedAt).Milliseconds(),
			RequestBody:        requestBodyText,
			ResponseBody:       logssvc.SummarizeAPICallResponseBody(responseBody),
			UpstreamURL:        upstreamURL,
			RequestContentType: strings.TrimSpace(spec.ContentType),
			// 只有调用方明确识别为生成请求的 POST 才标记可计费；日志写入层不再按 Source 猜测。
			Billable: logssvc.ProviderRequestIsBillable(method, requestKind),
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
		if svc.deps.Logs.LogUpstreamCall != nil {
			svc.deps.Logs.LogUpstreamCall(ctx, call)
		}
	}
	if err := spec.Validate(); err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	body, contentType, err := svc.protocolRequestBody(store, ctx, cfg, spec)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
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
	req, err := http.NewRequestWithContext(ctx, method, requestURL, body)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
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
		return nil, "", statusErr
	}
	emit(resp.StatusCode, data, nil)
	return data, ct, nil
}

func (svc Service) protocolRequestBody(store *gorm.DB, ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec) (io.Reader, string, error) {
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(spec.ContentType, ";")[0]))
	if spec.Body == nil && len(spec.Files) == 0 {
		return nil, "", nil
	}
	if len(spec.Files) > 0 && contentType != "multipart/form-data" {
		return nil, "", fmt.Errorf("protocol file parts require multipart/form-data")
	}
	switch contentType {
	case "", "application/json":
		data, err := json.Marshal(spec.Body)
		if err != nil {
			return nil, "", err
		}
		return bytes.NewReader(data), "application/json", nil
	case "application/x-www-form-urlencoded":
		values := url.Values{}
		for key, value := range generationsvc.ProtocolBodyObject(spec.Body) {
			for _, item := range generationsvc.ProtocolFormValues(value) {
				values.Add(key, item)
			}
		}
		return strings.NewReader(values.Encode()), contentType, nil
	case "multipart/form-data":
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		fields := generationsvc.ProtocolBodyObject(spec.Body)
		keys := make([]string, 0, len(fields))
		for key := range fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			for _, item := range generationsvc.ProtocolFormValues(fields[key]) {
				if err := writer.WriteField(key, item); err != nil {
					_ = writer.Close()
					return nil, "", err
				}
			}
		}
		for _, file := range spec.Files {
			data, detectedMIME, err := svc.protocolMediaBytes(store, ctx, cfg, file.Reference)
			if err != nil {
				_ = writer.Close()
				return nil, "", fmt.Errorf("读取 multipart 文件 %s 失败：%w", file.Name, err)
			}
			filename := generationsvc.SafeProtocolFilename(file.Filename)
			mimeType := strings.TrimSpace(file.MIMEType)
			if mimeType == "" {
				mimeType = detectedMIME
			}
			header := make(textproto.MIMEHeader)
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, file.Name, filename))
			if strings.TrimSpace(mimeType) == "" {
				mimeType = "application/octet-stream"
			}
			header.Set("Content-Type", mimeType)
			part, err := writer.CreatePart(header)
			if err != nil {
				_ = writer.Close()
				return nil, "", err
			}
			if _, err := part.Write(data); err != nil {
				_ = writer.Close()
				return nil, "", err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, "", err
		}
		return bytes.NewReader(body.Bytes()), writer.FormDataContentType(), nil
	case "application/octet-stream":
		switch value := spec.Body.(type) {
		case []byte:
			return bytes.NewReader(value), contentType, nil
		case string:
			if strings.HasPrefix(value, "data:") {
				mimeType, data, err := generationsvc.DecodeProtocolDataURL(value)
				if err != nil {
					return nil, "", err
				}
				if strings.TrimSpace(mimeType) == "" {
					mimeType = contentType
				}
				return bytes.NewReader(data), mimeType, nil
			}
			return strings.NewReader(value), contentType, nil
		default:
			return nil, "", fmt.Errorf("二进制协议请求体必须是字节或字符串")
		}
	default:
		return nil, "", fmt.Errorf("声明式协议暂不支持 %s 请求体", spec.ContentType)
	}
}

func (svc Service) protocolMediaBytes(store *gorm.DB, ctx context.Context, cfg generationsvc.ProtocolTransportConfig, reference protocol.MediaReference) ([]byte, string, error) {
	if dataURL := strings.TrimSpace(reference.DataURL); dataURL != "" {
		mimeType, data, err := generationsvc.DecodeProtocolDataURL(dataURL)
		return data, mimeType, err
	}
	raw := strings.TrimSpace(reference.URL)
	if strings.HasPrefix(raw, "data:") {
		mimeType, data, err := generationsvc.DecodeProtocolDataURL(raw)
		return data, mimeType, err
	}
	if raw == "" {
		return nil, "", errors.New("声明式协议媒体地址为空")
	}
	resolved, err := generationsvc.ResolveProtocolMediaURL(cfg.BaseURL, raw)
	if err != nil {
		return nil, "", err
	}
	if _, err := outbound.ValidateOutboundURL(resolved); err != nil {
		return nil, "", err
	}
	startedAt := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved, nil)
	if err != nil {
		return nil, "", err
	}
	if generationsvc.SameProtocolOrigin(cfg.BaseURL, resolved) {
		outbound.ApplyOutboundHeaders(req, cfg.Headers)
		pcfg := channelsservice.ProtocolChannelConfig{APIKey: cfg.APIKey, SecretKey: cfg.SecretKey}
		if err := ApplyProtocolAuth(req, pcfg, protocol.ManifestAuth{}); err != nil {
			return nil, "", err
		}
	}
	resp, err := svc.httpClient(10 * time.Minute).Do(req)
	if err != nil {
		svc.emitDownloadLog(store, ctx, resolved, startedAt, 0, nil, err)
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("下载参考素材失败 HTTP %d", resp.StatusCode)
		svc.emitDownloadLog(store, ctx, resolved, startedAt, resp.StatusCode, nil, statusErr)
		return nil, "", statusErr
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, generationsvc.MaxProtocolResponseBytes+1))
	if err != nil {
		svc.emitDownloadLog(store, ctx, resolved, startedAt, resp.StatusCode, nil, err)
		return nil, "", err
	}
	if int64(len(data)) > generationsvc.MaxProtocolResponseBytes {
		limitErr := fmt.Errorf("参考素材超过 %d MB 限制", generationsvc.MaxProtocolResponseBytes>>20)
		svc.emitDownloadLog(store, ctx, resolved, startedAt, resp.StatusCode, nil, limitErr)
		return nil, "", limitErr
	}
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" {
		mimeType = strings.TrimSpace(reference.MIMEType)
	}
	if mimeType == "" {
		mimeType = strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0])
	}
	svc.emitDownloadLog(store, ctx, resolved, startedAt, resp.StatusCode, nil, nil)
	return data, mimeType, nil
}

// emitDownloadLog 记录 GET 媒体下载（参考素材 / 结果文件）。
func (svc Service) emitDownloadLog(store *gorm.DB, ctx context.Context, rawURL string, startedAt time.Time, statusCode int, responseBody []byte, err error) {
	endpoint := rawURL
	if parsed, parseErr := url.Parse(rawURL); parseErr == nil && parsed.Path != "" {
		endpoint = parsed.Path
	}
	entry := generationdto.TaskLogEntry{
		Source:       "backend-task",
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
		if credential == "" || secret == "" {
			return errors.New("火山引擎 V4 鉴权需要 Access Key 和 Secret Key")
		}
		credentials := base.Credentials{
			AccessKeyID: credential, SecretAccessKey: secret,
			Region:  defaultString(auth.Region, "cn-north-1"),
			Service: strings.TrimSpace(auth.Service),
		}
		if credentials.Service == "" {
			return errors.New("火山引擎 V4 鉴权缺少 service")
		}
		signed := credentials.Sign(req)
		*req = *signed
		return nil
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
