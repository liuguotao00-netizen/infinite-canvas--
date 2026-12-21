package storage

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	qiniuClient "github.com/qiniu/go-sdk/v7/client"
	"github.com/tencentyun/cos-go-sdk-v5"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
)

// HTTPStatusError 是自签请求（阿里云 OSS）的非 2xx 响应。
type HTTPStatusError struct {
	Provider   string
	StatusCode int
	Code       string
	Status     string
	Detail     string
}

func (e *HTTPStatusError) Error() string {
	provider := e.Provider
	if provider == "" {
		provider = "对象存储"
	}
	return fmt.Sprintf("%s 请求失败：%s %s", provider, e.Status, e.Detail)
}

type storageErrorInfo struct {
	code       string
	statusCode int
}

func extractStorageError(err error) storageErrorInfo {
	var apiErr smithy.APIError
	var responseErr *smithyhttp.ResponseError
	if errors.As(err, &responseErr) {
		info := storageErrorInfo{statusCode: responseErr.HTTPStatusCode()}
		if errors.As(err, &apiErr) {
			info.code = strings.TrimSpace(apiErr.ErrorCode())
		}
		return info
	}
	if errors.As(err, &apiErr) {
		return storageErrorInfo{code: strings.TrimSpace(apiErr.ErrorCode())}
	}
	var statusErr *HTTPStatusError
	if errors.As(err, &statusErr) {
		return storageErrorInfo{code: strings.TrimSpace(statusErr.Code), statusCode: statusErr.StatusCode}
	}
	var cosErr *cos.ErrorResponse
	if errors.As(err, &cosErr) {
		status := 0
		if cosErr.Response != nil {
			status = cosErr.Response.StatusCode
		}
		return storageErrorInfo{code: strings.TrimSpace(cosErr.Code), statusCode: status}
	}
	var qiniuErr *qiniuClient.ErrorInfo
	if errors.As(err, &qiniuErr) {
		return storageErrorInfo{code: strings.TrimSpace(qiniuErr.ErrorCode), statusCode: qiniuErr.Code}
	}
	var ossErr *oss.ServiceError
	if errors.As(err, &ossErr) && ossErr != nil {
		return storageErrorInfo{code: strings.TrimSpace(ossErr.Code), statusCode: ossErr.StatusCode}
	}
	var tosServerErr *tos.TosServerError
	if errors.As(err, &tosServerErr) && tosServerErr != nil {
		return storageErrorInfo{code: strings.TrimSpace(tosServerErr.Code), statusCode: tosServerErr.StatusCode}
	}
	var tosStatusErr *tos.UnexpectedStatusCodeError
	if errors.As(err, &tosStatusErr) && tosStatusErr != nil {
		return storageErrorInfo{statusCode: tosStatusErr.StatusCode}
	}
	return storageErrorInfo{}
}

// DescribeStorageError 把存储 SDK 错误整理成可以直接展示给管理员的中文提示。
func DescribeStorageError(err error, serviceName string) string {
	if err == nil {
		return ""
	}
	if serviceName == "" {
		serviceName = "对象存储"
	}
	info := extractStorageError(err)
	detail := ""
	if info.code != "" {
		detail = "（" + info.code + "）"
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded) || isTimeoutError(err):
		return fmt.Sprintf("%s 连接超时，请检查 Endpoint 是否可从服务器访问", serviceName)
	case info.statusCode == http.StatusUnauthorized || info.statusCode == http.StatusForbidden:
		return fmt.Sprintf("%s 鉴权失败%s：请检查 Access Key、Secret Key 与 Bucket 读写权限", serviceName, detail)
	case info.statusCode == http.StatusNotFound || strings.EqualFold(info.code, "NoSuchBucket"):
		return fmt.Sprintf("%s Bucket 不存在或 Endpoint 配置有误%s：请核对 Bucket 与 Endpoint 是否属于同一区域", serviceName, detail)
	case info.statusCode == http.StatusTooManyRequests:
		return fmt.Sprintf("%s 请求过于频繁或额度受限%s，请稍后重试", serviceName, detail)
	case info.statusCode >= http.StatusInternalServerError:
		return fmt.Sprintf("%s 服务暂时不可用（HTTP %d）%s，请稍后重试", serviceName, info.statusCode, detail)
	case info.statusCode == http.StatusBadRequest:
		return fmt.Sprintf("%s 拒绝了测试请求%s：请检查 Endpoint、Region 与 Bucket 是否匹配", serviceName, detail)
	case info.statusCode > 0:
		return fmt.Sprintf("%s 返回异常响应（HTTP %d）%s", serviceName, info.statusCode, detail)
	case strings.EqualFold(info.code, "RequestError") || strings.EqualFold(info.code, "RequestCanceled") || isNetworkError(err):
		return fmt.Sprintf("%s 无法连接：%s", serviceName, strings.TrimSpace(err.Error()))
	case info.code != "":
		return fmt.Sprintf("%s 返回错误%s", serviceName, detail)
	default:
		return fmt.Sprintf("%s 请求失败：%s", serviceName, strings.TrimSpace(err.Error()))
	}
}

func isTimeoutError(err error) bool {
	var networkErr net.Error
	if errors.As(err, &networkErr) && networkErr.Timeout() {
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "timeout") || strings.Contains(message, "deadline exceeded") || strings.Contains(message, "i/o timeout")
}

func isNetworkError(err error) bool {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"connection refused", "connection reset", "broken pipe", "no such host", "unexpected eof", "tls handshake"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}
