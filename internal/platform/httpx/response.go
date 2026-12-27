// Package httpx 是 HTTP 层唯一的响应信封、错误映射与请求解码实现。
// 所有 handler 必须经由本包输出 JSON，禁止自建信封或把内部错误直接回显给客户端。
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"syscall"

	"mfncanvas/internal/platform/kernel"
)

// Response 是统一的 JSON 信封：reason 与 requestId 只出现在顶层，不再复制进 data。
type Response struct {
	Code      int    `json:"code"`
	Reason    string `json:"reason,omitempty"`
	Data      any    `json:"data,omitempty"`
	Msg       string `json:"msg,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

func responseRequestID(w http.ResponseWriter) string {
	if w == nil {
		return ""
	}
	return strings.TrimSpace(w.Header().Get("X-Request-ID"))
}

// OK 输出成功信封；HTTP 状态固定 200，创建类接口如需 201 由调用方显式使用 WriteJSONWithStatus。
func OK(w http.ResponseWriter, data any) {
	writeJSONWithStatus(w, http.StatusOK, Response{Code: kernel.CodeOK, Data: data, Msg: "ok"})
}

// Fail 输出 400 参数/业务失败信封（硬切后不再返回 HTTP 200 + code:1）。
func Fail(w http.ResponseWriter, msg string) {
	FailWithStatus(w, http.StatusBadRequest, msg)
}

// FailWithStatus 以指定 HTTP 状态返回业务失败信封。
func FailWithStatus(w http.ResponseWriter, status int, msg string) {
	if status < 400 || status > 599 {
		status = http.StatusBadRequest
	}
	writeJSONWithStatus(w, status, Response{
		Code:      1,
		Reason:    string(kernel.ReasonForStatus(status)),
		Msg:       msg,
		RequestID: responseRequestID(w),
	})
}

// WriteJSONWithStatus 写入指定状态的 JSON 响应并附加统一安全头。
func WriteJSONWithStatus(w http.ResponseWriter, status int, value any) {
	writeJSONWithStatus(w, status, value)
}

func writeJSONWithStatus(w http.ResponseWriter, status int, value any) {
	if w == nil {
		return
	}
	h := w.Header()
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", "application/json; charset=utf-8")
	}
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-store")
	}
	if h.Get("X-Content-Type-Options") == "" {
		h.Set("X-Content-Type-Options", "nosniff")
	}
	if h.Get("Referrer-Policy") == "" {
		h.Set("Referrer-Policy", "same-origin")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func isNetworkClientAbort(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, http.ErrAbortHandler) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "broken pipe") ||
		strings.Contains(lower, "connection reset by peer") ||
		strings.Contains(lower, "client disconnected")
}

// FailError 是错误到 HTTP 响应的唯一映射实现。
func FailError(w http.ResponseWriter, err error) {
	if w == nil {
		return
	}
	if err == nil {
		Fail(w, "请求失败")
		return
	}
	requestID := responseRequestID(w)
	var appErr *kernel.AppError
	hasAppErr := errors.As(err, &appErr) && appErr != nil
	// 非 4xx 业务 AppError 的 context.Canceled 或网络断连统一返回 HTTP 499 + 标准 JSON 错误信封 + WARN 日志，
	// 绝不静默 return 导致 Gin 补发 200 空体。
	is4xxAppErr := hasAppErr && appErr.Status > 0 && appErr.Status < http.StatusInternalServerError
	if !is4xxAppErr && (errors.Is(err, context.Canceled) || isNetworkClientAbort(err)) {
		slog.Warn("request canceled or client disconnected", "request_id", requestID, "err", err)
		writeJSONWithStatus(w, kernel.CodeClientClosedRequest, Response{
			Code:      1,
			Reason:    string(kernel.ReasonClientCanceled),
			Msg:       "请求已取消",
			RequestID: requestID,
		})
		return
	}
	if hasAppErr {
		status := appErr.Status
		if status < 400 || status > 599 {
			status = http.StatusBadRequest
		}
		reason := appErr.Reason
		if reason == "" {
			reason = kernel.ReasonForStatus(status)
		}
		publicMsg := strings.TrimSpace(appErr.PublicMessage)
		if appErr.Cause != nil || publicMsg != "" || status >= http.StatusInternalServerError {
			slog.Error("request failed", "request_id", requestID, "reason", string(reason), "detail", appErr.Message, "err", err)
		}
		msg := appErr.Error()
		if publicMsg != "" {
			msg = publicMsg
		}
		writeJSONWithStatus(w, status, Response{
			Code:      1,
			Reason:    string(reason),
			Data:      appErr.Details,
			Msg:       msg,
			RequestID: requestID,
			Retryable: appErr.Retryable,
		})
		return
	}
	// 未分类错误一律 500 通用文案，完整错误只写服务端日志（带 request_id），避免回显 SQL、路径或上游响应。
	slog.Error("unhandled request error", "request_id", requestID, "err", err)
	writeJSONWithStatus(w, http.StatusInternalServerError, Response{
		Code:      1,
		Reason:    string(kernel.ReasonInternal),
		Msg:       "内部错误",
		RequestID: requestID,
	})
}
