package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type bridgeRequest struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	TaskID         string    `json:"taskId"`
	BridgeID       string    `json:"bridgeId"`
	Payload        jsonMap   `json:"payload"`
	LeaseToken     string    `json:"leaseToken"`
	LeaseExpiresAt time.Time `json:"leaseExpiresAt"`
	Checkpoint     jsonMap   `json:"checkpoint,omitempty"`
}

type bridgeResponseError struct {
	StatusCode int
	Message    string
}

func (err *bridgeResponseError) Error() string {
	return err.Message
}

// comfyHTTPStatusError 保留 ComfyUI HTTP 非 2xx 状态码，供提交结果分类判断。
type comfyHTTPStatusError struct {
	StatusCode int
	Body       string
}

func (err *comfyHTTPStatusError) Error() string {
	return fmt.Sprintf("HTTP %d: %.500s", err.StatusCode, err.Body)
}

// submissionUnknownError 表示提交可能已到达 ComfyUI 但结果未知（网络断连/5xx/408/409/425/429/响应缺失等），
// 回传服务端时必须携带 dispatch=unknown，绝不按确认失败自动退款或换键重发。
type submissionUnknownError struct {
	cause error
}

func (err *submissionUnknownError) Error() string { return err.cause.Error() }
func (err *submissionUnknownError) Unwrap() error { return err.cause }

// submissionRejectedError 表示 ComfyUI 明确 4xx 业务拒绝（非 408/409/425/429）提交，
// 可确认未受理；回传服务端时携带 dispatch=rejected，允许按失败退款/后续重试。
type submissionRejectedError struct {
	cause error
}

func (err *submissionRejectedError) Error() string { return err.cause.Error() }
func (err *submissionRejectedError) Unwrap() error { return err.cause }

// upstreamFailedError 表示 ComfyUI 已受理并在 /history 中明确返回 error/failed 终态。
type upstreamFailedError struct {
	cause error
}

func (err *upstreamFailedError) Error() string { return err.cause.Error() }
func (err *upstreamFailedError) Unwrap() error { return err.cause }

// comfySubmissionResultUnknown 判断提交失败时 ComfyUI 是否可能已受理：
// 仅非 408/409/425/429 的 4xx 业务拒绝可确认未受理；其余状态、网络断连/超时、响应不可解析/缺 prompt_id 均为未知。
func comfySubmissionResultUnknown(err error) bool {
	var statusErr *comfyHTTPStatusError
	if !errors.As(err, &statusErr) {
		return true
	}
	code := statusErr.StatusCode
	if code < 400 || code >= 500 {
		return true
	}
	switch code {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooEarly, http.StatusTooManyRequests:
		return true
	default:
		return false
	}
}

func newReusableTransport() *http.Transport {
	return &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

// 全局复用三类 HTTP 客户端与 Transport，避免高频心跳/下载泄漏连接池与文件描述符。
var (
	bridgeHTTP       = &http.Client{Timeout: 70 * time.Second, Transport: newReusableTransport()}
	comfyHTTP        = &http.Client{Timeout: 10 * time.Minute, Transport: newReusableTransport()}
	checkComfyClient = &http.Client{Timeout: 5 * time.Second, Transport: newReusableTransport()}
)

func pollRequest(
	ctx context.Context,
	options bridgeOptions,
	store *recoveryStore,
	queue string,
) (*bridgeRequest, error) {
	var data struct {
		Request             *bridgeRequest `json:"request"`
		CleanupAcknowledged bool           `json:"cleanupAcknowledged"`
	}
	query := url.Values{"queue": []string{queue}}
	var cleanup *outboxItem
	if store != nil && queue == "execute" {
		for _, item := range loadRecoveryFiles[outboxItem](store.outboxDir) {
			if item.Acknowledged && !item.LeaseRejected {
				cleanup = &item
				query.Set("cleanupRequestId", item.RequestID)
				query.Set("cleanupLeaseToken", stringValue(item.Body["leaseToken"]))
				break
			}
		}
	}
	endpoint := options.Server + "/api/bridge/comfy/poll?" + query.Encode()
	if err := requestBridgeJSONContext(ctx, options, http.MethodGet, endpoint, nil, &data); err != nil {
		return nil, err
	}
	if cleanup != nil && data.CleanupAcknowledged {
		if err := store.removeOutboxLease(
			cleanup.RequestID,
			stringValue(cleanup.Body["leaseToken"]),
		); err != nil {
			return nil, err
		}
	}
	return data.Request, nil
}

func inspectLoop(ctx context.Context, options bridgeOptions) {
	for ctx.Err() == nil {
		request, err := pollRequest(ctx, options, nil, "inspect")
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge 工作流检查失败：%v\n", err)
			if !sleepContext(ctx, 2500*time.Millisecond) {
				return
			}
			continue
		}
		if request != nil {
			executeInspectRequest(ctx, options, *request)
		}
	}
}

func executeInspectRequest(ctx context.Context, options bridgeOptions, request bridgeRequest) {
	completion := jsonMap{
		"requestId":  request.ID,
		"leaseToken": request.LeaseToken,
		"status":     "succeeded",
	}
	checkpoint := &promptCheckpoint{}
	leaseContext, cancelLease := context.WithCancel(ctx)
	leaseDone := make(chan struct{})
	go renewLeaseLoop(
		leaseContext,
		options,
		request,
		checkpoint,
		func(error) { cancelLease() },
		leaseDone,
	)
	result, err := inspectWorkflow(leaseContext, options, request.Payload)
	cancelLease()
	<-leaseDone
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		completion["status"] = "failed"
		completion["error"] = err.Error()
	} else {
		completion["result"] = result
	}
	if err := submitResultWithRetry(ctx, options, completion); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 结果回传失败（请求 %s）：%v\n", request.ID, err)
	}
}

func submitResultWithRetry(ctx context.Context, options bridgeOptions, body jsonMap) error {
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var acknowledged bool
		acknowledged, last = submitResult(ctx, options, body)
		if last == nil && acknowledged {
			return nil
		}
		if last == nil {
			last = errors.New("Bridge 服务尚未确认结果")
		}
		if leaseWasReplaced(last) {
			return last
		}
		if attempt < 2 {
			if !sleepContext(ctx, time.Duration(attempt+1)*time.Second) {
				return ctx.Err()
			}
		}
	}
	return last
}

func requestBridgeJSONContext(
	ctx context.Context,
	options bridgeOptions,
	method, endpoint string,
	body any,
	target any,
) error {
	return requestJSONContext(ctx, bridgeHTTP, method, endpoint, body, target, func(request *http.Request) {
		request.Header.Set("Authorization", "Bearer "+options.Token)
	})
}

func requestComfyJSONContext(
	ctx context.Context,
	method, endpoint string,
	body any,
	target any,
) error {
	return requestJSONContext(ctx, comfyHTTP, method, endpoint, body, target, nil)
}

func requestJSONContext(
	ctx context.Context,
	client *http.Client,
	method, endpoint string,
	body any,
	target any,
	headers func(*http.Request),
) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if headers != nil {
		headers(request)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (128<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 128<<20 {
		return errors.New("Bridge 服务响应超过 128MB")
	}
	if client == bridgeHTTP {
		var envelope struct {
			Code  any             `json:"code"`
			Data  json.RawMessage `json:"data"`
			Msg   string          `json:"msg"`
			Error string          `json:"error"`
		}
		if json.Unmarshal(data, &envelope) != nil {
			return fmt.Errorf("Bridge 服务返回非 JSON：HTTP %d", response.StatusCode)
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 || numberValue(envelope.Code) != 0 {
			return &bridgeResponseError{
				StatusCode: response.StatusCode,
				Message: firstNonEmpty(
					envelope.Msg,
					envelope.Error,
					fmt.Sprintf("Bridge 服务 HTTP %d", response.StatusCode),
				),
			}
		}
		if target != nil && len(envelope.Data) > 0 && string(envelope.Data) != "null" {
			return json.Unmarshal(envelope.Data, target)
		}
		return nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &comfyHTTPStatusError{StatusCode: response.StatusCode, Body: string(data)}
	}
	if target != nil {
		return json.Unmarshal(data, target)
	}
	return nil
}

// checkComfyUI 复用全局 checkComfyClient 并排空响应体，保护 HTTP keep-alive 连接池复用。
func checkComfyUI(ctx context.Context, comfy string) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(comfy, "/")+"/system_stats", nil)
	if err != nil {
		return false
	}
	response, err := checkComfyClient.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	return response.StatusCode >= 200 && response.StatusCode < 300
}

func randomID() string {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(data)
}

func cloneMap(value jsonMap) (jsonMap, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var cloned jsonMap
	if err := json.Unmarshal(data, &cloned); err != nil {
		return nil, err
	}
	return cloned, nil
}

func mapValue(value any) (jsonMap, bool) {
	if item, ok := value.(jsonMap); ok {
		return item, true
	}
	item, ok := value.(map[string]any)
	return jsonMap(item), ok
}

func sliceValue(value any) []any {
	items, _ := value.([]any)
	return items
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	data, _ := json.Marshal(value)
	return strings.TrimSpace(string(data))
}

func boolValue(value any) bool {
	result, _ := value.(bool)
	return result
}

func numberValue(value any) float64 {
	switch item := value.(type) {
	case float64:
		return item
	case json.Number:
		result, _ := item.Float64()
		return result
	case string:
		result, _ := strconv.ParseFloat(item, 64)
		return result
	default:
		return 0
	}
}

func firstValue(values ...any) any {
	for _, value := range values {
		if value != nil && stringValue(value) != "" {
			return value
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
