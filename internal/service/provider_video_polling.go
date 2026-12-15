package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const defaultVideoPollInterval = 30 * time.Second

type videoPollPolicy struct {
	Interval         time.Duration
	MaxDownloadTries int
	Sleep            func(context.Context, time.Duration) error
}

type videoPollOutcome struct {
	Done       bool
	Result     map[string]interface{}
	RetryAfter time.Duration
}

type videoDownloadError struct {
	TaskID string
	Cause  error
}

func (e videoDownloadError) Error() string {
	if strings.TrimSpace(e.TaskID) == "" {
		return fmt.Sprintf("视频结果下载失败：%v", e.Cause)
	}
	return fmt.Sprintf("视频结果下载失败（任务 %s）：%v", e.TaskID, e.Cause)
}

func (e videoDownloadError) Unwrap() error { return e.Cause }

func defaultVideoPollPolicy() videoPollPolicy {
	return videoPollPolicy{
		Interval:         defaultVideoPollInterval,
		MaxDownloadTries: 3,
		Sleep:            sleepContext,
	}
}

// runVideoPollLoop 在新建任务时只交回上游任务 ID。已有 resume ID 时只查一次；
// 未完成则交给任务 worker 回查，避免在领取租约里空转到上游超时。
func runVideoPollLoop(ctx context.Context, taskID string, policy videoPollPolicy, query func(context.Context) (videoPollOutcome, error)) (map[string]interface{}, error) {
	delay := 15 * time.Second
	if policy.Interval > 0 && policy.Interval < delay {
		delay = policy.Interval
	}
	if resumedProviderRequestID(ctx) == "" {
		return nil, ProviderStatePendingError{TaskID: taskID, Stage: "后台仍在生成", Detached: true, PollDelay: delay}
	}
	outcome, err := query(withProviderRequestKind(ctx, "poll"))
	if err != nil {
		if retry, _ := retryableVideoPollError(ctx, err); retry || isTransientResponseDecodeError(err) {
			return nil, ProviderStatePendingError{TaskID: taskID, Stage: "等待上游任务同步", Detached: true, PollDelay: delay}
		}
		return nil, err
	}
	if outcome.Done {
		if outcome.Result != nil {
			if _, ok := outcome.Result["taskId"]; !ok {
				outcome.Result["taskId"] = taskID
			}
		}
		return outcome.Result, nil
	}
	if outcome.RetryAfter > 0 {
		delay = outcome.RetryAfter
	}
	return nil, ProviderStatePendingError{TaskID: taskID, Stage: "后台仍在生成", Detached: true, PollDelay: delay}
}

func normalizeVideoPollPolicy(policy videoPollPolicy) videoPollPolicy {
	if policy.Interval <= 0 {
		policy.Interval = defaultVideoPollInterval
	}
	if policy.MaxDownloadTries <= 0 {
		policy.MaxDownloadTries = 3
	}
	if policy.Sleep == nil {
		policy.Sleep = sleepContext
	}
	return policy
}

func runVideoDownload(ctx context.Context, taskID string, policy videoPollPolicy, download func(context.Context) ([]byte, string, error)) ([]byte, string, error) {
	policy = normalizeVideoPollPolicy(policy)
	var lastErr error
	for attempt := 1; attempt <= policy.MaxDownloadTries; attempt++ {
		data, mimeType, err := download(ctx)
		if err == nil {
			return data, mimeType, nil
		}
		lastErr = err
		retry, _ := retryableVideoPollError(ctx, err)
		if !retry || attempt == policy.MaxDownloadTries {
			return nil, "", videoDownloadError{TaskID: taskID, Cause: err}
		}
		delay := max(policy.Interval, providerRetryAfter(err))
		if err := policy.Sleep(ctx, delay); err != nil {
			return nil, "", err
		}
	}
	return nil, "", videoDownloadError{TaskID: taskID, Cause: lastErr}
}

func retryableVideoPollError(ctx context.Context, err error) (retry bool, notFound bool) {
	if err == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return false, false
	}
	var downloadError videoDownloadError
	if errors.As(err, &downloadError) {
		return false, false
	}
	var recoveryError *mediaRecoveryError
	if errors.As(err, &recoveryError) {
		return false, false
	}
	if isTransientResponseDecodeError(err) {
		return true, false
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) {
		return true, false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true, false
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		if isProviderTaskNotReadyError(httpErr) {
			return true, true
		}
		if httpErr.StatusCode == http.StatusNotFound {
			return true, true
		}
		switch httpErr.StatusCode {
		case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooEarly, http.StatusTooManyRequests:
			return true, false
		default:
			return httpErr.StatusCode >= http.StatusInternalServerError, false
		}
	}
	if isTransientTransportError(err) {
		return true, false
	}
	var networkError net.Error
	if errors.As(err, &networkError) {
		return networkError.Timeout() || networkError.Temporary(), false
	}
	return false, false
}

// isTransientTransportError 识别读写阶段的连接中断。Go 对读写阶段的 ECONNRESET 等错误
// 返回 Temporary()=false，只看 net.Error 会把已提交任务的一次网络抖动当成永久失败。
func isTransientTransportError(err error) bool {
	var urlError *url.Error
	var opError *net.OpError
	if !errors.As(err, &urlError) && !errors.As(err, &opError) {
		return false
	}
	for _, target := range []error{io.EOF, syscall.ECONNRESET, syscall.ECONNABORTED, syscall.EPIPE} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

func isTransientResponseDecodeError(err error) bool {
	var decodeError providerResponseDecodeError
	if errors.As(err, &decodeError) {
		return true
	}
	var syntaxError *json.SyntaxError
	return errors.As(err, &syntaxError)
}

func isProviderTaskNotReadyError(httpErr providerHTTPError) bool {
	if httpErr.StatusCode != http.StatusBadRequest && httpErr.StatusCode != http.StatusNotFound {
		return false
	}
	var payload map[string]any
	if json.Unmarshal([]byte(httpErr.Body), &payload) != nil {
		return false
	}
	code, message := providerFailureDetails(payload)
	for _, value := range []string{code, message} {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "task_not_exist", "task_not_found", "task not exist", "task not found":
			return true
		}
	}
	return false
}

func providerRetryAfter(err error) time.Duration {
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) && httpErr.RetryAfter > 0 {
		return httpErr.RetryAfter
	}
	return 0
}
