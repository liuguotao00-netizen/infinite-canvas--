package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
)

type handwrittenResumeKey struct{}
type handwrittenRequestKindKey struct{}

type providerResponseDecodeError struct {
	Err error
}

func (e providerResponseDecodeError) Error() string { return e.Err.Error() }
func (e providerResponseDecodeError) Unwrap() error { return e.Err }

type providerHTTPError struct {
	StatusCode int
	Status     string
	Body       string
	RetryAfter time.Duration
}

func (e providerHTTPError) Error() string {
	msg := strings.TrimSpace(e.Body)
	if msg == "" {
		msg = e.Status
	}
	if msg == "" {
		msg = fmt.Sprintf("上游 HTTP %d", e.StatusCode)
	}
	return truncateRunes(msg, 240)
}

type imageResponse struct {
	Data  []map[string]interface{} `json:"data"`
	Error map[string]interface{}   `json:"error"`
	Code  *int                     `json:"code"`
	Msg   string                   `json:"msg"`
}

const seedream55Model = "doubao-seedream-5-5-261028"

func withHandwrittenResumeID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, handwrittenResumeKey{}, strings.TrimSpace(id))
}

func resumedProviderRequestID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(handwrittenResumeKey{}).(string)
	return strings.TrimSpace(id)
}

func withProviderRequestKind(ctx context.Context, requestKind string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, handwrittenRequestKindKey{}, strings.TrimSpace(requestKind))
}

func providerRequestKindFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	kind, _ := ctx.Value(handwrittenRequestKindKey{}).(string)
	return strings.TrimSpace(kind)
}

func apiURL(baseURL, path string) string {
	return apiURLWithDefaultPrefix(baseURL, path, "/v1")
}

func applyProviderAuth(req *http.Request, config generation.Config) {
	if req == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(config.APIFormat)) {
	case "claude":
		req.Header.Set("x-api-key", config.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case "gemini":
		req.Header.Set("x-goog-api-key", config.APIKey)
	default:
		req.Header.Set("Authorization", "Bearer "+config.APIKey)
	}
}

func dataURL(mimeType string, data []byte) string {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + strings.Split(mimeType, ";")[0] + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func withSystemPrompt(config generation.Config, prompt string) string {
	systemPrompt := strings.TrimSpace(config.SystemPrompt)
	if systemPrompt == "" {
		return prompt
	}
	return systemPrompt + "\n\n" + prompt
}

func firstJSONString(payload map[string]interface{}, keys ...string) (string, error) {
	if payload == nil {
		return "", errors.New("上游返回为空")
	}
	for _, key := range keys {
		raw, ok := payload[key]
		if !ok || raw == nil {
			continue
		}
		switch value := raw.(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value), nil
			}
		case float64:
			return fmt.Sprintf("%.0f", value), nil
		case json.Number:
			return value.String(), nil
		default:
			text := strings.TrimSpace(fmt.Sprint(value))
			if text != "" && text != "<nil>" {
				return text, nil
			}
		}
	}
	return "", fmt.Errorf("缺少字段 %s", strings.Join(keys, "/"))
}

func openAIImageInputURL(media generation.Media) (string, error) {
	value := strings.TrimSpace(media.DataURL)
	if strings.HasPrefix(value, "data:image/") {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考图片 MIME 类型无效，请重新读取或上传图片")
	}
	value = strings.TrimSpace(media.URL)
	if strings.HasPrefix(value, "data:image/") || isPublicMediaURL(value) {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考图片 MIME 类型无效，请重新读取或上传图片")
	}
	return "", errors.New("OpenAI 文本多模态参考图片需要公网 URL 或 base64 data URL")
}

func mediaBytes(media generation.Media) ([]byte, string, error) {
	value := strings.TrimSpace(media.DataURL)
	if value == "" {
		value = strings.TrimSpace(media.URL)
	}
	if strings.HasPrefix(value, "data:") {
		header, encoded, ok := strings.Cut(value, ",")
		if !ok {
			return nil, "", errors.New("data URL 格式错误")
		}
		mimeType := strings.TrimPrefix(strings.Split(strings.TrimPrefix(header, "data:"), ";")[0], " ")
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, "", err
		}
		return raw, normalizedMediaMimeType(defaultString(mimeType, media.Type), raw), nil
	}
	if !isPublicMediaURL(value) {
		return nil, "", errors.New("后端任务队列需要 data URL 或公网 URL 形式的参考素材")
	}
	if _, err := outbound.ValidateOutboundURL(value); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(withProviderRequestKind(context.Background(), model.AICallRequestKindDownload), http.MethodGet, value, nil)
	if err != nil {
		return nil, "", err
	}
	data, err := doHandwrittenBinary(req)
	if err != nil {
		return nil, "", err
	}
	mimeType := normalizedMediaMimeType(media.Type, data)
	return data, mimeType, nil
}

func providerFailureDetails(payload map[string]interface{}) (string, string) {
	if payload == nil {
		return "", ""
	}
	if errValue, ok := payload["error"].(map[string]interface{}); ok {
		return stringField(errValue, "code"), firstNonEmpty(stringField(errValue, "message"), stringField(errValue, "msg"))
	}
	return stringField(payload, "code"), firstNonEmpty(stringField(payload, "message"), stringField(payload, "msg"))
}

func providerGeneratedFileLimit(ctx context.Context) (int64, error) {
	_ = ctx
	return maxProtocolResponseBytes, nil
}

func formatStorageLimit(limit int64) string {
	if limit >= 1<<20 {
		return fmt.Sprintf("%d MB", limit>>20)
	}
	return fmt.Sprintf("%d B", limit)
}

func isSeedream55Model(modelName string) bool {
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	return modelName == seedream55Model || strings.Contains(modelName, "seedream-5-5")
}

func validateSeedream55Input(input generation.Input) error {
	if input.Config.InterfaceType != string(model.ChannelInterfaceVolcengineArkImage) || !isSeedream55Model(input.Config.Model) {
		return nil
	}
	if len(input.ReferenceImages) > 10 || input.Mask != nil {
		return BadAuthRequest("Seedream 5.5 最多支持 10 张参考图，不支持蒙版参数")
	}
	if input.Config.Count != "" && input.Config.Count != "1" {
		return BadAuthRequest("Seedream 5.5 普通生图每次只支持一张，请分别提交生成任务")
	}
	options := input.ImageParameters
	if options["layerDecomposition"] == true {
		if len(input.ReferenceImages) != 1 {
			return BadAuthRequest("Seedream 5.5 图层拆分必须输入一张图片")
		}
		return nil
	}
	if options["background"] == "transparent" && options["outputFormat"] == "jpeg" {
		return BadAuthRequest("Seedream 5.5 透明背景须使用 PNG 输出格式")
	}
	size := strings.TrimSpace(input.Config.Size)
	if strings.EqualFold(size, "1K") || strings.EqualFold(size, "1.5K") || strings.EqualFold(size, "2K") {
		return nil
	}
	widthText, heightText, ok := strings.Cut(strings.ToLower(size), "x")
	width, widthErr := strconv.ParseInt(widthText, 10, 64)
	height, heightErr := strconv.ParseInt(heightText, 10, 64)
	if !ok || widthErr != nil || heightErr != nil || width <= 0 || height <= 0 || width > 100000 || height > 100000 || width*height < 921600 || width*height > 4624220 || width > 16*height || height > 16*width {
		return BadAuthRequest("Seedream 5.5 输出尺寸须为 1K/1.5K/2K，或 921600–4624220 像素且宽高比在 1:16–16:1 之间")
	}
	return nil
}
