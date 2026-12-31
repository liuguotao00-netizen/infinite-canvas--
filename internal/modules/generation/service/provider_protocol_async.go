// 声明式协议的素材前置上传，以及提交结果不明确时的回执补查。

package service

import (
	"context"
	"errors"
	"io"

	"mfncanvas/internal/shared/protocol"
	"mfncanvas/internal/shared/taskstate"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

const ProtocolReceiptLookupAttempts = 3

const EvoLinkSeedAudioUploadBaseURL = "https://files-api.evolink.ai"

func ProtocolReceiptAdapter(adapter protocol.Adapter) (protocol.ReceiptAdapter, bool) {
	lookup, ok := adapter.(protocol.ReceiptAdapter)
	if !ok || lookup.ReceiptPolicy() == nil {
		return nil, false
	}
	return lookup, true
}

func EnsureProtocolIdempotencyKey(request *protocol.GenerationRequest) {
	if request == nil {
		return
	}
	if request.Extra == nil {
		request.Extra = map[string]any{}
	}
	if key, _ := request.Extra["idempotencyKey"].(string); strings.TrimSpace(key) != "" {
		return
	}
	request.Extra["idempotencyKey"] = uuid.NewString()
}

func DeclarativeCreateUsable(created protocol.CreateResult) bool {
	return strings.TrimSpace(created.TaskID) != "" || created.Status == protocol.StatusFailed || created.Status == protocol.StatusCancelled || created.Result != nil
}

func ParseDeclarativeCreate(ctx context.Context, adapter protocol.Adapter, request protocol.GenerationRequest, body []byte) (protocol.CreateResult, error) {
	if parser, ok := adapter.(protocol.RequestAwareCreateParser); ok {
		return parser.ParseCreateWithRequest(ctx, request, body)
	}
	return adapter.ParseCreate(ctx, body)
}

func ProtocolRetryAfter(err error) time.Duration {
	var httpErr ProtocolHTTPStatusError
	if errors.As(err, &httpErr) && httpErr.RetryAfter > 0 {
		return httpErr.RetryAfter
	}
	return 0
}

func RetryableReceiptLookup(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if taskstate.IsDefinitiveUnsubmittedError(err) {
		return false
	}
	var httpErr ProtocolHTTPStatusError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode >= http.StatusInternalServerError ||
			httpErr.StatusCode == http.StatusRequestTimeout ||
			httpErr.StatusCode == http.StatusConflict ||
			httpErr.StatusCode == http.StatusTooEarly
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return true
	}
	var urlError *url.Error
	var opError *net.OpError
	if errors.As(err, &urlError) || errors.As(err, &opError) {
		for _, target := range []error{io.EOF, syscall.ECONNRESET, syscall.ECONNABORTED, syscall.EPIPE} {
			if errors.Is(err, target) {
				return true
			}
		}
	}
	return false
}
