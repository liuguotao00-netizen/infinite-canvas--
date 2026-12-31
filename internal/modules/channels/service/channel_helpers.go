package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

// UpstreamHTTPError 包装上游渠道返回的真实 HTTP 状态码与原始响应片段，
// Unwrap 保留底层 *kernel.AppError 契约，供巡检与诊断提取类型化状态码而不再做裸数字子串匹配。
type UpstreamHTTPError struct {
	StatusCode int
	RawBody    string
	Err        error
}

func (e *UpstreamHTTPError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *UpstreamHTTPError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// HTTPStatusCode 返回上游返回的真实 HTTP 状态码。
func (e *UpstreamHTTPError) HTTPStatusCode() int {
	if e == nil {
		return 0
	}
	return e.StatusCode
}

// ExtractHTTPStatusCode 从类型化错误链中提取上游 HTTP 状态码（不存在返回 0）。
func ExtractHTTPStatusCode(err error) int {
	if err == nil {
		return 0
	}
	var coded interface{ HTTPStatusCode() int }
	if errors.As(err, &coded) && coded != nil {
		return coded.HTTPStatusCode()
	}
	return 0
}

// ExtractUpstreamErrorBody 提取上游原始错误响应文本（供结构化错误码解析）。
func ExtractUpstreamErrorBody(err error) string {
	if err == nil {
		return ""
	}
	var upstream *UpstreamHTTPError
	if errors.As(err, &upstream) && upstream != nil && strings.TrimSpace(upstream.RawBody) != "" {
		return upstream.RawBody
	}
	return err.Error()
}

// ReadAdminChannelError 解析上游渠道管理请求（如拉取模型目录）的错误响应并返回带真实 HTTP 状态码的类型化错误。
func ReadAdminChannelError(body []byte, statusCode int, fallback string) error {
	rawBody := strings.TrimSpace(string(body))
	var appErr error
	var payload struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg string `json:"msg"`
	}
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil {
		if payload.Error != nil && strings.TrimSpace(payload.Error.Message) != "" {
			appErr = kernel.NewBusinessError(kernel.ReasonBadGateway, payload.Error.Message)
		} else if strings.TrimSpace(payload.Msg) != "" {
			appErr = kernel.NewBusinessError(kernel.ReasonBadGateway, payload.Msg)
		}
	}
	if appErr == nil {
		switch {
		case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
			appErr = kernel.NewBusinessError(kernel.ReasonBadGateway, fmt.Sprintf("上游接口鉴权失败（%d），请检查 API Key、套餐权限或模型权限", statusCode))
		case statusCode == http.StatusTooManyRequests:
			appErr = kernel.NewBusinessError(kernel.ReasonBadGateway, "上游接口限流或额度不足（429），请稍后重试或检查额度")
		case statusCode > 0:
			appErr = kernel.NewBusinessError(kernel.ReasonBadGateway, fmt.Sprintf("%s：%d", fallback, statusCode))
		default:
			appErr = kernel.NewBusinessError(kernel.ReasonBadGateway, fallback)
		}
	}
	return &UpstreamHTTPError{
		StatusCode: statusCode,
		RawBody:    rawBody,
		Err:        appErr,
	}
}

// ProviderSecureHash 对渠道标识字段列表生成稳定的 16 位十六进制 SHA-256 摘要。
func ProviderSecureHash(parts []string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:16]
}
