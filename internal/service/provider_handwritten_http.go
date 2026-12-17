package service

import (
	"bytes"
	"context"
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
	"time"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
)

type geminiOperation map[string]any

func postJSON(ctx context.Context, config generation.Config, path string, body any, target any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	applyProviderAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doHandwrittenJSON(req, target)
}

func getJSON(ctx context.Context, config generation.Config, path string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	applyProviderAuth(req, config)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doHandwrittenJSON(req, target)
}

func postForm(ctx context.Context, config generation.Config, path string, contentType string, body io.Reader, target any) error {
	var data []byte
	if body != nil {
		if raw, readErr := io.ReadAll(io.LimitReader(body, maxProtocolResponseBytes+1)); readErr == nil {
			data = raw
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", contentType)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doHandwrittenJSON(req, target)
}

func postBinary(ctx context.Context, config generation.Config, path string, body any) ([]byte, string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	applyProviderAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	raw, err := doHandwrittenBinary(req)
	if err != nil {
		return nil, "", err
	}
	return raw, http.DetectContentType(raw), nil
}

func getBinary(ctx context.Context, config generation.Config, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(config.BaseURL, path), nil)
	if err != nil {
		return nil, "", err
	}
	applyProviderAuth(req, config)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	raw, err := doHandwrittenBinary(req)
	if err != nil {
		return nil, "", err
	}
	return raw, http.DetectContentType(raw), nil
}

func getExternalBinary(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	raw, err := doHandwrittenBinary(req)
	if err != nil {
		return nil, "", err
	}
	return raw, http.DetectContentType(raw), nil
}

func getProviderExternalBinary(ctx context.Context, config generation.Config, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	if sameProviderOrigin(config.BaseURL, rawURL) {
		applyProviderAuth(req, config)
		outbound.ApplyOutboundHeaders(req, config.Headers)
	}
	raw, err := doHandwrittenBinary(req)
	if err != nil {
		return nil, "", err
	}
	return raw, http.DetectContentType(raw), nil
}

func sameProviderOrigin(baseURL string, rawURL string) bool {
	base, baseErr := url.Parse(strings.TrimSpace(baseURL))
	target, targetErr := url.Parse(strings.TrimSpace(rawURL))
	if baseErr != nil || targetErr != nil || base.Scheme == "" || base.Host == "" || target.Scheme == "" || target.Host == "" {
		return false
	}
	return strings.EqualFold(base.Scheme, target.Scheme) && strings.EqualFold(base.Host, target.Host)
}

func writeField(writer *multipart.Writer, key string, value string) {
	_ = writer.WriteField(key, value)
}

func writeMediaPart(writer *multipart.Writer, field string, media generation.Media) error {
	raw, mimeType, err := mediaBytes(media)
	if err != nil {
		return err
	}
	filename := providerMediaFilename(media, mimeType)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": filename}))
	header.Set("Content-Type", mimeType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = part.Write(raw)
	return err
}

func providerMediaFilename(media generation.Media, mimeType string) string {
	base := strings.TrimSpace(media.ID)
	if base == "" {
		base = "reference"
	}
	var builder strings.Builder
	for _, char := range base {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			builder.WriteRune(char)
			if builder.Len() >= 64 {
				break
			}
		}
	}
	base = builder.String()
	if base == "" {
		base = "reference"
	}
	extensions, _ := mime.ExtensionsByType(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	extension := ".bin"
	if len(extensions) > 0 {
		extension = extensions[0]
	}
	return "reference-" + base + extension
}

func postGeminiJSON(ctx context.Context, config generation.Config, path string, body any, target any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	rawURL := apiURLWithDefaultPrefix(config.BaseURL, path, "/v1beta")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doHandwrittenJSON(req, target)
}

func getGeminiJSON(ctx context.Context, config generation.Config, path string, target any) error {
	rawURL := apiURLWithDefaultPrefix(config.BaseURL, path, "/v1beta")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doHandwrittenJSON(req, target)
}

func deleteProviderTask(ctx context.Context, config generation.Config, path string) error {
	rawURL := apiURLWithDefaultPrefix(config.BaseURL, path, "/v1")
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	data, err := doHandwrittenBinary(req)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) > 0 && !json.Valid(data) {
		return errors.New("上游取消接口返回了无法识别的内容")
	}
	return nil
}

func doHandwrittenJSON(req *http.Request, target any) error {
	data, err := doHandwrittenBinary(req)
	if err != nil {
		return err
	}
	if target == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("上游返回了无法识别的内容：%w", err)
	}
	return nil
}

// doHandwrittenBinary 只发出站请求，同时把每次调用写入 ai_call_logs。
// 生成费用记在任务账单上；日志里的 billable 固定为 false，避免同一次生成重复计费。
func doHandwrittenBinary(req *http.Request) ([]byte, error) {
	if req == nil || req.URL == nil {
		return nil, errors.New("上游请求无效")
	}
	startedAt := time.Now()
	requestBody := ""
	if req.GetBody != nil {
		if body, bodyErr := req.GetBody(); bodyErr == nil {
			if raw, readErr := io.ReadAll(io.LimitReader(body, aiLogRequestTextLimit+1)); readErr == nil {
				requestBody = summarizeAICallRequestText(string(raw))
			}
			_ = body.Close()
		}
	}
	ctx := req.Context()
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	endpoint := req.URL.Path
	if endpoint == "" {
		endpoint = req.URL.String()
	}
	emit := func(statusCode int, responseBody []byte, err error) {
		requestKind := providerRequestKindFromContext(ctx)
		if requestKind == "" {
			requestKind = aiCallRequestKindFromMethod(method)
		}
		record := AICallLogInput{
			Endpoint:     endpoint,
			Method:       method,
			RequestKind:  requestKind,
			StatusCode:   statusCode,
			DurationMs:   time.Since(startedAt).Milliseconds(),
			RequestBody:  requestBody,
			ResponseBody: summarizeAICallResponseBody(responseBody),
			Billable:     boolPtr(false),
		}
		if err != nil {
			record.Error = err.Error()
		}
		EmitAICallLog(ctx, record)
	}
	if _, err := outbound.ValidateOutboundURL(req.URL.String()); err != nil {
		emit(0, nil, err)
		return nil, err
	}
	client := outbound.OutboundHTTPClient(2 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		emit(0, nil, err)
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxProtocolResponseBytes+1))
	if err != nil {
		emit(resp.StatusCode, nil, err)
		return nil, err
	}
	if int64(len(data)) > maxProtocolResponseBytes {
		limitErr := fmt.Errorf("上游响应超过 %d MB 限制", maxProtocolResponseBytes>>20)
		emit(resp.StatusCode, nil, limitErr)
		return nil, limitErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := providerHTTPError{
			StatusCode: resp.StatusCode,
			Status:     resp.Status,
			Body:       truncateRunes(string(data), 240),
		}
		emit(resp.StatusCode, data, statusErr)
		return nil, statusErr
	}
	emit(resp.StatusCode, data, nil)
	return data, nil
}

func cancelHandwrittenProviderTask(ctx context.Context, config generation.Config, providerRequestID string) error {
	switch {
	case config.InterfaceType == string(model.ChannelInterfaceGeminiVeo):
		path := "/" + strings.TrimLeft(providerRequestID, "/") + ":cancel"
		return postGeminiJSON(ctx, config, path, map[string]any{}, &map[string]any{})
	case model.IsVolcengineArkVideoProtocol(model.ChannelInterfaceType(config.InterfaceType)):
		path := "/contents/generations/tasks/" + url.PathEscape(providerRequestID)
		return deleteProviderTask(ctx, config, path)
	default:
		return errors.New("当前上游协议不支持取消")
	}
}

func queryHandwrittenProviderCancellation(ctx context.Context, config generation.Config, providerRequestID string) (providerCancellationOutcome, string, error) {
	switch {
	case config.InterfaceType == string(model.ChannelInterfaceGeminiVeo):
		// Gemini 用 operation.error 表示取消终态，这里保留该字段再判断。
		var operation geminiOperation
		if err := getGeminiJSON(ctx, config, "/"+strings.TrimLeft(providerRequestID, "/"), &operation); err != nil {
			return "", "", err
		}
		if done, _ := operation["done"].(bool); !done {
			return providerCancellationPending, "running", nil
		}
		if errorValue, ok := operation["error"].(map[string]any); ok {
			code := strings.TrimSpace(stringField(errorValue, "code"))
			message := strings.ToLower(stringField(errorValue, "message"))
			if code == "1" || code == "1.0" || strings.Contains(message, "cancel") {
				return providerCancellationConfirmed, "cancelled", nil
			}
			return providerCancellationFailed, firstNonEmpty(message, "failed"), nil
		}
		return providerCancellationSucceeded, "succeeded", nil
	case model.IsVolcengineArkVideoProtocol(model.ChannelInterfaceType(config.InterfaceType)):
		var state map[string]any
		if err := getJSON(ctx, config, "/contents/generations/tasks/"+url.PathEscape(providerRequestID), &state); err != nil {
			return "", "", err
		}
		if data, ok := state["data"].(map[string]any); ok {
			state = data
		}
		status := strings.ToLower(strings.TrimSpace(stringField(state, "status")))
		switch status {
		case "cancelled", "canceled":
			return providerCancellationConfirmed, status, nil
		case "succeeded", "completed":
			return providerCancellationSucceeded, status, nil
		case "failed", "expired":
			return providerCancellationFailed, status, nil
		case "queued", "running", "processing", "pending":
			return providerCancellationPending, status, nil
		default:
			return providerCancellationPending, firstNonEmpty(status, "unknown"), nil
		}
	default:
		return "", "", errors.New("当前上游协议不支持取消状态查询")
	}
}
