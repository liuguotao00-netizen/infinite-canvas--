// 声明式协议出站 HTTP：JSON、表单、multipart 与二进制请求体。

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
	"mfncanvas/internal/protocol"
)

const maxProtocolResponseBytes = 32 << 20

type protocolTransportConfig struct {
	BaseURL   string
	APIKey    string
	SecretKey string
	Headers   []outbound.OutboundHeader
}

// protocolHTTPStatusError 保留上游状态码，供回执查询判断这次失败能否补查。
type protocolHTTPStatusError struct {
	StatusCode int
	Body       string
	RetryAfter time.Duration
}

func (e protocolHTTPStatusError) Error() string {
	return fmt.Sprintf("上游 HTTP %d: %s", e.StatusCode, truncateProtocolErrorBody([]byte(e.Body)))
}

func protocolRequestURL(baseURL string, spec protocol.RequestSpec) (string, error) {
	if !spec.OriginPath {
		return appendProtocolQuery(apiURLForProtocol(baseURL, spec.Path), spec.Query)
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("协议根路径请求的 Base URL 无效")
	}
	requestPath, err := url.Parse(spec.Path)
	if err != nil || !strings.HasPrefix(requestPath.Path, "/") {
		return "", fmt.Errorf("协议根路径请求必须使用绝对路径")
	}
	base.Path = requestPath.Path
	base.RawPath = requestPath.RawPath
	base.RawQuery = requestPath.RawQuery
	base.Fragment = ""
	return appendProtocolQuery(base.String(), spec.Query)
}

func appendProtocolQuery(rawURL string, values map[string][]string) (string, error) {
	if len(values) == 0 {
		return rawURL, nil
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	for key, items := range values {
		for _, item := range items {
			query.Add(key, item)
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func apiURLForProtocol(baseURL, path string) string {
	return apiURLWithDefaultPrefix(strings.TrimSpace(baseURL), path, "/v1")
}

func executeProtocolRequest(ctx context.Context, cfg protocolTransportConfig, spec protocol.RequestSpec) ([]byte, error) {
	data, _, err := executeProtocolBinaryRequest(ctx, cfg, spec)
	return data, err
}

func executeProtocolBinaryRequest(ctx context.Context, cfg protocolTransportConfig, spec protocol.RequestSpec) ([]byte, string, error) {
	return executeProtocolBinaryRequestWithConsumer(ctx, cfg, spec, nil)
}

// executeProtocolBinaryRequestWithConsumer 在读取成功响应时把每个片段交给 consume。
// 文本 SSE 必须在响应结束前看到增量；consume 为 nil 时仍一次性读完整响应。
func executeProtocolBinaryRequestWithConsumer(ctx context.Context, cfg protocolTransportConfig, spec protocol.RequestSpec, consume func(string, []byte)) ([]byte, string, error) {
	startedAt := time.Now()
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	requestBodyText := summarizeAPICallRequestBody(spec.Body)
	upstreamURL := ""
	emit := func(statusCode int, responseBody []byte, err error) {
		requestKind := providerRequestKindFromContext(ctx)
		if requestKind == "" {
			requestKind = apiCallRequestKindFromMethod(method)
		}
		call := model.ApiCallLog{
			Source:             "backend-task",
			Path:               strings.TrimSpace(spec.Path),
			Method:             method,
			RequestKind:        requestKind,
			StatusCode:         statusCode,
			DurationMs:         time.Since(startedAt).Milliseconds(),
			RequestBody:        requestBodyText,
			ResponseBody:       summarizeAPICallResponseBody(responseBody),
			UpstreamURL:        upstreamURL,
			RequestContentType: strings.TrimSpace(spec.ContentType),
			Billable:           false,
		}
		if err != nil {
			call.Error = err.Error()
			if statusCode == 0 {
				var httpErr protocolHTTPStatusError
				if errors.As(err, &httpErr) {
					call.StatusCode = httpErr.StatusCode
				}
			}
		}
		LogUpstreamCall(ctx, call)
	}
	if err := spec.Validate(); err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	body, contentType, err := protocolRequestBody(ctx, cfg, spec)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	requestURL, err := protocolRequestURL(cfg.BaseURL, spec)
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
	pcfg := protocolChannelConfig{APIKey: cfg.APIKey, SecretKey: cfg.SecretKey}
	if err := applyProtocolAuth(req, pcfg, spec.Auth); err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	if consume != nil {
		req.Header.Set("Accept", "text/event-stream")
	}
	client := outbound.OutboundHTTPClient(10 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		emit(0, nil, err)
		return nil, "", err
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	var data []byte
	var readErr error
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && consume != nil {
		data, readErr = readProtocolResponseChunks(resp.Body, ct, consume)
	} else {
		data, readErr = readLimitedProtocolBody(resp.Body)
	}
	if readErr != nil {
		emit(resp.StatusCode, data, readErr)
		return nil, "", readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := protocolHTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       string(data),
			RetryAfter: parseProtocolRetryAfter(resp.Header.Get("Retry-After")),
		}
		emit(resp.StatusCode, data, statusErr)
		return nil, "", statusErr
	}
	emit(resp.StatusCode, data, nil)
	return data, ct, nil
}

func readLimitedProtocolBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxProtocolResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxProtocolResponseBytes {
		return nil, fmt.Errorf("上游响应超过 %d MB 限制", maxProtocolResponseBytes>>20)
	}
	return data, nil
}

func readProtocolResponseChunks(body io.Reader, mimeType string, consume func(string, []byte)) ([]byte, error) {
	limited := io.LimitReader(body, maxProtocolResponseBytes+1)
	var buffered bytes.Buffer
	chunk := make([]byte, 32<<10)
	for {
		n, readErr := limited.Read(chunk)
		if n > 0 {
			if int64(buffered.Len()+n) > maxProtocolResponseBytes {
				return nil, fmt.Errorf("上游响应超过 %d MB 限制", maxProtocolResponseBytes>>20)
			}
			_, _ = buffered.Write(chunk[:n])
			if consume != nil {
				consume(mimeType, chunk[:n])
			}
		}
		if errors.Is(readErr, io.EOF) {
			return buffered.Bytes(), nil
		}
		if readErr != nil {
			return nil, readErr
		}
	}
}

func protocolRequestBody(ctx context.Context, cfg protocolTransportConfig, spec protocol.RequestSpec) (io.Reader, string, error) {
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
		for key, value := range protocolBodyObject(spec.Body) {
			for _, item := range protocolFormValues(value) {
				values.Add(key, item)
			}
		}
		return strings.NewReader(values.Encode()), contentType, nil
	case "multipart/form-data":
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		fields := protocolBodyObject(spec.Body)
		keys := make([]string, 0, len(fields))
		for key := range fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			for _, item := range protocolFormValues(fields[key]) {
				if err := writer.WriteField(key, item); err != nil {
					_ = writer.Close()
					return nil, "", err
				}
			}
		}
		for _, file := range spec.Files {
			data, detectedMIME, err := protocolMediaBytes(ctx, cfg, file.Reference)
			if err != nil {
				_ = writer.Close()
				return nil, "", fmt.Errorf("读取 multipart 文件 %s 失败：%w", file.Name, err)
			}
			filename := safeProtocolFilename(file.Filename)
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
				mimeType, data, err := decodeProtocolDataURL(value)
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

func protocolBodyObject(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func protocolFormValues(value any) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			result = append(result, protocolFormValues(item)...)
		}
		return result
	case string:
		return []string{typed}
	case bool:
		return []string{strconv.FormatBool(typed)}
	case float64:
		return []string{strconv.FormatFloat(typed, 'f', -1, 64)}
	case int:
		return []string{strconv.Itoa(typed)}
	case json.Number:
		return []string{typed.String()}
	default:
		data, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		return []string{string(data)}
	}
}

func safeProtocolFilename(value string) string {
	value = strings.TrimSpace(value)
	if index := strings.LastIndexAny(value, `/\\`); index >= 0 {
		value = value[index+1:]
	}
	value = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '"' {
			return -1
		}
		return r
	}, value)
	if value == "" {
		return "upload.bin"
	}
	return value
}

func protocolMediaBytes(ctx context.Context, cfg protocolTransportConfig, reference protocol.MediaReference) ([]byte, string, error) {
	if dataURL := strings.TrimSpace(reference.DataURL); dataURL != "" {
		mimeType, data, err := decodeProtocolDataURL(dataURL)
		return data, mimeType, err
	}
	raw := strings.TrimSpace(reference.URL)
	if strings.HasPrefix(raw, "data:") {
		mimeType, data, err := decodeProtocolDataURL(raw)
		return data, mimeType, err
	}
	if raw == "" {
		return nil, "", errors.New("声明式协议媒体地址为空")
	}
	resolved, err := resolveProtocolMediaURL(cfg.BaseURL, raw)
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
	if sameProtocolOrigin(cfg.BaseURL, resolved) {
		outbound.ApplyOutboundHeaders(req, cfg.Headers)
		pcfg := protocolChannelConfig{APIKey: cfg.APIKey, SecretKey: cfg.SecretKey}
		if err := applyProtocolAuth(req, pcfg, protocol.ManifestAuth{}); err != nil {
			return nil, "", err
		}
	}
	client := outbound.OutboundHTTPClient(10 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		emitDownloadLog(ctx, resolved, startedAt, 0, nil, err)
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("下载参考素材失败 HTTP %d", resp.StatusCode)
		emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, statusErr)
		return nil, "", statusErr
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxProtocolResponseBytes+1))
	if err != nil {
		emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, err)
		return nil, "", err
	}
	if int64(len(data)) > maxProtocolResponseBytes {
		limitErr := fmt.Errorf("参考素材超过 %d MB 限制", maxProtocolResponseBytes>>20)
		emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, limitErr)
		return nil, "", limitErr
	}
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" {
		mimeType = strings.TrimSpace(reference.MIMEType)
	}
	if mimeType == "" {
		mimeType = strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0])
	}
	emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, nil)
	return data, mimeType, nil
}

// emitDownloadLog 记录 GET 媒体下载（参考素材 / 结果文件）。
func emitDownloadLog(ctx context.Context, rawURL string, startedAt time.Time, statusCode int, responseBody []byte, err error) {
	endpoint := rawURL
	if parsed, parseErr := url.Parse(rawURL); parseErr == nil && parsed.Path != "" {
		endpoint = parsed.Path
	}
	call := model.ApiCallLog{
		Source:       "backend-task",
		Path:         endpoint,
		Method:       http.MethodGet,
		RequestKind:  model.ApiCallRequestKindDownload,
		StatusCode:   statusCode,
		DurationMs:   time.Since(startedAt).Milliseconds(),
		ResponseBody: summarizeAPICallResponseBody(responseBody),
		UpstreamURL:  rawURL,
		Billable:     false,
	}
	if err != nil {
		call.Error = err.Error()
	}
	LogUpstreamCall(ctx, call)
}

func decodeProtocolDataURL(value string) (string, []byte, error) {
	header, encoded, ok := strings.Cut(strings.TrimSpace(value), ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(strings.ToLower(header), ";base64") {
		return "", nil, errors.New("data URL 格式无效")
	}
	mimeType := strings.TrimPrefix(header, "data:")
	if index := strings.LastIndex(strings.ToLower(mimeType), ";base64"); index >= 0 {
		mimeType = mimeType[:index]
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", nil, err
	}
	return mimeType, data, nil
}

func resolveProtocolMediaURL(baseURL, rawURL string) (string, error) {
	reference, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("解析声明式协议媒体地址失败：%w", err)
	}
	if reference.IsAbs() {
		if (reference.Scheme != "http" && reference.Scheme != "https") || reference.Host == "" {
			return "", errors.New("声明式协议媒体地址只支持完整的 HTTP 或 HTTPS URL")
		}
		return reference.String(), nil
	}
	if reference.Host != "" {
		return "", errors.New("声明式协议媒体地址不能使用 scheme-relative URL")
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || !base.IsAbs() || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return "", errors.New("解析声明式协议媒体地址失败：渠道 Base URL 无效")
	}
	resolved := base.ResolveReference(reference)
	if !sameProtocolOrigin(base.String(), resolved.String()) {
		return "", errors.New("声明式协议媒体地址超出渠道来源")
	}
	return resolved.String(), nil
}

func sameProtocolOrigin(baseURL, rawURL string) bool {
	base, baseErr := url.Parse(strings.TrimSpace(baseURL))
	target, targetErr := url.Parse(strings.TrimSpace(rawURL))
	if baseErr != nil || targetErr != nil || base.Scheme == "" || base.Host == "" || target.Scheme == "" || target.Host == "" {
		return false
	}
	return strings.EqualFold(base.Scheme, target.Scheme) && strings.EqualFold(base.Host, target.Host)
}

func parseProtocolRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		if delay := time.Until(at); delay > 0 {
			return delay
		}
	}
	return 0
}

func truncateProtocolErrorBody(data []byte) string {
	text := strings.TrimSpace(string(data))
	if len(text) > 512 {
		return text[:512] + "…"
	}
	return text
}
