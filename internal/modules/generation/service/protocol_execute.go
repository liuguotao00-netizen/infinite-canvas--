// 声明式协议出站 HTTP：JSON、表单、multipart 与二进制请求体。

package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	channelsservice "mfncanvas/internal/modules/channels/service"

	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
	"net/url"
	"strings"
	"time"
)

const MaxProtocolResponseBytes = 32 << 20

type ProtocolTransportConfig struct {
	BaseURL string
	APIKey  string
	Headers []outbound.OutboundHeader
}

// ProtocolHTTPStatusError 保留上游真实 HTTP 状态码，实现 taskstate.UpstreamHTTPStatusError 供回执补查、切线与计费终态判定。
type ProtocolHTTPStatusError struct {
	StatusCode int
	Body       string
	RetryAfter time.Duration
}

func (e ProtocolHTTPStatusError) UpstreamHTTPStatus() int {
	return e.StatusCode
}

func (e ProtocolHTTPStatusError) Error() string {
	return fmt.Sprintf("上游 HTTP %d: %s", e.StatusCode, truncateProtocolErrorBody([]byte(e.Body)))
}

func ProtocolRequestURL(baseURL string, spec protocol.RequestSpec) (string, error) {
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
	return channelsservice.ApiURLWithDefaultPrefix(strings.TrimSpace(baseURL), path, "/v1")
}

func ReadLimitedProtocolBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, MaxProtocolResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > MaxProtocolResponseBytes {
		return nil, fmt.Errorf("上游响应超过 %d MB 限制", MaxProtocolResponseBytes>>20)
	}
	return data, nil
}

func ReadProtocolResponseChunks(body io.Reader, mimeType string, consume func(string, []byte)) ([]byte, error) {
	limited := io.LimitReader(body, MaxProtocolResponseBytes+1)
	var buffered bytes.Buffer
	chunk := make([]byte, 32<<10)
	for {
		n, readErr := limited.Read(chunk)
		if n > 0 {
			if int64(buffered.Len()+n) > MaxProtocolResponseBytes {
				return nil, fmt.Errorf("上游响应超过 %d MB 限制", MaxProtocolResponseBytes>>20)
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
