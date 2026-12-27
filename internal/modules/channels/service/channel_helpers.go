package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"mfncanvas/internal/platform/kernel"
)

// NormalizeModelChannelBaseURL 规范化模型渠道基础地址，保留已识别的版本路径前缀并去除末尾斜杠。
func NormalizeModelChannelBaseURL(baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err == nil && parsed.Scheme != "" && parsed.Host != "" {
		path := strings.TrimRight(parsed.Path, "/")
		lowerPath := strings.ToLower(path)
		for _, versionPath := range []string{"/api/plan/v3", "/api/paas/v4"} {
			if index := strings.Index(lowerPath, versionPath); index >= 0 {
				end := index + len(versionPath)
				if len(lowerPath) == end || lowerPath[end] == '/' {
					parsed.Path = path[:end]
					parsed.RawPath = ""
					parsed.RawQuery = ""
					parsed.Fragment = ""
					return strings.TrimRight(parsed.String(), "/")
				}
			}
		}
	}
	return baseURL
}

// ReadAdminChannelError 解析上游渠道管理请求（如拉取模型目录）的错误响应并返回安全错误消息。
func ReadAdminChannelError(body []byte, statusCode int, fallback string) error {
	var payload struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg string `json:"msg"`
	}
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil {
		if payload.Error != nil && strings.TrimSpace(payload.Error.Message) != "" {
			return kernel.NewBusinessError(kernel.ReasonBadGateway, payload.Error.Message)
		}
		if strings.TrimSpace(payload.Msg) != "" {
			return kernel.NewBusinessError(kernel.ReasonBadGateway, payload.Msg)
		}
	}
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return kernel.NewBusinessError(kernel.ReasonBadGateway, fmt.Sprintf("上游接口鉴权失败（%d），请检查 API Key、套餐权限或模型权限", statusCode))
	}
	if statusCode == http.StatusTooManyRequests {
		return kernel.NewBusinessError(kernel.ReasonBadGateway, "上游接口限流或额度不足（429），请稍后重试或检查额度")
	}
	if statusCode > 0 {
		return kernel.NewBusinessError(kernel.ReasonBadGateway, fmt.Sprintf("%s：%d", fallback, statusCode))
	}
	return kernel.NewBusinessError(kernel.ReasonBadGateway, fallback)
}

// ProviderSecureHash 对渠道标识字段列表生成稳定的 16 位十六进制 SHA-256 摘要。
func ProviderSecureHash(parts []string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:16]
}
