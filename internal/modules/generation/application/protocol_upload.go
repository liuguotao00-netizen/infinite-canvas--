package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func (svc Service) uploadProtocolMedia(store *gorm.DB, ctx context.Context, input channelsvc.Input, transport generationsvc.ProtocolTransportConfig, adapter protocol.Adapter, request *protocol.GenerationRequest) error {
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
	if input.Config.InterfaceType == "evolink-seed-audio" {
		uploadTransport.BaseURL = generationsvc.EvoLinkSeedAudioUploadBaseURL
	}
	assign := func(items []protocol.MediaReference) error {
		for index := range items {
			item := &items[index]
			value := kernel.FirstNonBlankRaw(item.URL, item.DataURL)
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
				body, err := svc.executeProtocolRequest(store, generationsvc.WithProviderRequestKind(ctx, "upload"), uploadTransport, spec)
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

func (svc Service) lookupProtocolSubmission(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, request protocol.GenerationRequest, lookup protocol.ReceiptAdapter, delay time.Duration) (string, error) {
	spec, err := lookup.BuildReceipt(ctx, protocol.RequestContext{BaseURL: transport.BaseURL, Request: request})
	if err == nil {
		for attempt := 1; attempt <= generationsvc.ProtocolReceiptLookupAttempts; attempt++ {
			if err = generationsvc.SleepContext(ctx, delay); err != nil {
				break
			}
			var body []byte
			body, err = svc.executeProtocolRequest(store, ctx, transport, spec)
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
			if !generationsvc.RetryableReceiptLookup(err) {
				break
			}
			delay = generationsvc.MaxDuration(time.Duration(attempt)*10*time.Second, generationsvc.ProtocolRetryAfter(err))
		}
	}
	key := ""
	if request.Extra != nil {
		key, _ = request.Extra["idempotencyKey"].(string)
	}
	return "", fmt.Errorf("原订单 %s 的提交回执尚未确认，请使用原订单键核对：%v", strings.TrimSpace(key), err)
}
