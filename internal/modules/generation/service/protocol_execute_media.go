// 声明式协议出站 HTTP：JSON、表单、multipart 与二进制请求体。

package service

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func ProtocolBodyObject(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func ProtocolFormValues(value any) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			result = append(result, ProtocolFormValues(item)...)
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

func SafeProtocolFilename(value string) string {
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

func DecodeProtocolDataURL(value string) (string, []byte, error) {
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

func ResolveProtocolMediaURL(baseURL, rawURL string) (string, error) {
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
	if !SameProtocolOrigin(base.String(), resolved.String()) {
		return "", errors.New("声明式协议媒体地址超出渠道来源")
	}
	return resolved.String(), nil
}

func SameProtocolOrigin(baseURL, rawURL string) bool {
	base, baseErr := url.Parse(strings.TrimSpace(baseURL))
	target, targetErr := url.Parse(strings.TrimSpace(rawURL))
	if baseErr != nil || targetErr != nil || base.Scheme == "" || base.Host == "" || target.Scheme == "" || target.Host == "" {
		return false
	}
	return strings.EqualFold(base.Scheme, target.Scheme) && strings.EqualFold(base.Host, target.Host)
}

func ParseProtocolRetryAfter(value string) time.Duration {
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
