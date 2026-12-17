// 声明式协议的素材前置上传，以及提交结果不明确时的回执补查。

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

const protocolReceiptLookupAttempts = 3

const evoLinkSeedAudioUploadBaseURL = "https://files-api.evolink.ai"

func uploadProtocolMedia(ctx context.Context, input generation.Input, transport protocolTransportConfig, adapter protocol.Adapter, request *protocol.GenerationRequest) error {
	uploader, ok := adapter.(protocol.MediaUploadAdapter)
	if !ok || request == nil || len(uploader.UploadKinds()) == 0 {
		return nil
	}
	allowed := map[string]bool{}
	for _, kind := range uploader.UploadKinds() {
		allowed[kind] = true
	}
	uploaded := map[string]string{}
	uploadTransport := transport
	if input.Config.InterfaceType == string(model.ChannelInterfaceEvoLinkSeedAudio) {
		uploadTransport.BaseURL = evoLinkSeedAudioUploadBaseURL
	}
	assign := func(items []protocol.MediaReference) error {
		for index := range items {
			item := &items[index]
			value := firstNonEmpty(item.URL, item.DataURL)
			if !allowed[item.Kind] || value == "" {
				continue
			}
			key := item.Kind + "\x00" + value
			id, done := uploaded[key]
			if !done {
				spec, err := uploader.BuildUpload(ctx, protocol.RequestContext{BaseURL: uploadTransport.BaseURL, Request: *request}, *item)
				if err != nil {
					return err
				}
				body, err := executeProtocolRequest(withProviderRequestKind(ctx, "upload"), uploadTransport, spec)
				if err != nil {
					return fmt.Errorf("上传参考素材失败：%w", err)
				}
				id, err = uploader.ParseUpload(ctx, body)
				if err != nil {
					return err
				}
				if strings.TrimSpace(id) == "" {
					return errors.New("上游素材上传没有返回素材 ID")
				}
				uploaded[key] = id
			}
			metadata := make(map[string]any, len(item.Metadata)+1)
			for name, field := range item.Metadata {
				metadata[name] = field
			}
			metadata[protocol.MediaUploadIDKey] = id
			item.Metadata = metadata
		}
		return nil
	}
	for _, items := range [][]protocol.MediaReference{request.Images, request.Videos, request.Audios, request.Inputs} {
		if err := assign(items); err != nil {
			return err
		}
	}
	return nil
}

func protocolReceiptAdapter(adapter protocol.Adapter) (protocol.ReceiptAdapter, bool) {
	lookup, ok := adapter.(protocol.ReceiptAdapter)
	if !ok || lookup.ReceiptPolicy() == nil {
		return nil, false
	}
	return lookup, true
}

func ensureProtocolIdempotencyKey(request *protocol.GenerationRequest) {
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

func declarativeCreateUsable(created protocol.CreateResult) bool {
	return strings.TrimSpace(created.TaskID) != "" || created.Status == protocol.StatusFailed || created.Status == protocol.StatusCancelled || created.Result != nil
}

func parseDeclarativeCreate(ctx context.Context, adapter protocol.Adapter, request protocol.GenerationRequest, body []byte) (protocol.CreateResult, error) {
	if parser, ok := adapter.(protocol.RequestAwareCreateParser); ok {
		return parser.ParseCreateWithRequest(ctx, request, body)
	}
	return adapter.ParseCreate(ctx, body)
}

func lookupProtocolSubmission(ctx context.Context, transport protocolTransportConfig, request protocol.GenerationRequest, lookup protocol.ReceiptAdapter, delay time.Duration) (string, error) {
	spec, err := lookup.BuildReceipt(ctx, protocol.RequestContext{BaseURL: transport.BaseURL, Request: request})
	if err == nil {
		for attempt := 1; attempt <= protocolReceiptLookupAttempts; attempt++ {
			if err = sleepContext(ctx, delay); err != nil {
				break
			}
			var body []byte
			body, err = executeProtocolRequest(ctx, transport, spec)
			if err == nil {
				var state protocol.ReceiptResult
				state, err = lookup.ParseReceipt(ctx, body)
				if err == nil && state.State == protocol.ReceiptProcessing {
					delay = 2 * time.Second
					err = errors.New("原订单仍在受理中")
					continue
				}
				if err == nil && state.State == protocol.ReceiptRejected {
					return "", errors.New("原订单未受理")
				}
				if err == nil {
					taskID := strings.TrimSpace(state.TaskID)
					if taskID == "" {
						err = errors.New("上游已受理的回执缺少任务 ID")
						break
					}
					return taskID, nil
				}
				break
			}
			if !retryableReceiptLookup(err) {
				break
			}
			delay = maxDuration(time.Duration(attempt)*10*time.Second, protocolRetryAfter(err))
		}
	}
	key := ""
	if request.Extra != nil {
		key, _ = request.Extra["idempotencyKey"].(string)
	}
	return "", fmt.Errorf("原订单 %s 的提交回执尚未确认，请使用原订单键核对：%v", strings.TrimSpace(key), err)
}

func protocolRetryAfter(err error) time.Duration {
	var httpErr protocolHTTPStatusError
	if errors.As(err, &httpErr) && httpErr.RetryAfter > 0 {
		return httpErr.RetryAfter
	}
	return 0
}

func retryableReceiptLookup(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var httpErr protocolHTTPStatusError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusTooManyRequests || httpErr.StatusCode >= http.StatusInternalServerError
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
