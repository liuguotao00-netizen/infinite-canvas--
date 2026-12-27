package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
)

type WorkflowResultMediaStore func(ctx context.Context, task *generationsvc.WorkflowTaskRecord, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error)

// WorkflowResultMediaFileStore 以受控临时文件流式落库工作流产物，突破 32MB 内存硬限并匹配 Comfy 128MB 限制。
type WorkflowResultMediaFileStore func(ctx context.Context, task *generationsvc.WorkflowTaskRecord, mime string, stream *storagesvc.MediaStreamFile, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error)

type resultRewrite struct {
	ctx       context.Context
	task      *generationsvc.WorkflowTaskRecord
	store     WorkflowResultMediaStore
	storeFile WorkflowResultMediaFileStore
	maxBytes  int64
	cache     map[string]generationsvc.StoredResultRef
}

func (rewrite *resultRewrite) value(value any) (any, error) {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if generationsvc.EmbeddedResultField(key) {
				continue
			}
			next, err := rewrite.value(child)
			if err != nil {
				return nil, err
			}
			item[key] = next
		}
		if err := rewrite.collapseMediaMap(item); err != nil {
			return nil, err
		}
		return item, nil
	case []any:
		for index, child := range item {
			next, err := rewrite.value(child)
			if err != nil {
				return nil, err
			}
			item[index] = next
		}
		return item, nil
	case string:
		if !generationsvc.EmbeddedResultString(item) {
			return item, nil
		}
		ref, err := rewrite.storePayload(item, "", nil, generationsvc.ResultMediaMeta{})
		if err != nil {
			return nil, err
		}
		return ref.Url, nil
	default:
		return value, nil
	}
}

// TaskResultReferencesOnlyStreaming 将 result_json 中的 data URL / base64 流式解码至受控临时文件后落库，
// 避免大视频/音频产物整包进入 Go 堆内存，并突破 32MB 限制（上限由 maxBytes 控制）。
func TaskResultReferencesOnlyStreaming(ctx context.Context, task *generationsvc.WorkflowTaskRecord, result map[string]any, maxBytes int64, storeFile WorkflowResultMediaFileStore) (map[string]any, error) {
	if result == nil {
		return map[string]any{}, nil
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	rewrite := &resultRewrite{ctx: ctx, task: task, storeFile: storeFile, maxBytes: maxBytes, cache: map[string]generationsvc.StoredResultRef{}}
	cleaned, err := rewrite.value(payload)
	if err != nil {
		return nil, err
	}
	if err := generationsvc.RejectEmbeddedResultPayload(cleaned); err != nil {
		return nil, err
	}
	out, _ := cleaned.(map[string]any)
	if out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func streamWorkflowPayloadToTempFile(payload, fallbackMIME string, maxBytes int64) (*storagesvc.MediaStreamFile, string, error) {
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return nil, "", errors.New("生成结果内联数据无效")
	}
	mimeType := strings.TrimSpace(fallbackMIME)
	var src io.Reader
	if strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma < 0 {
			return nil, "", errors.New("生成结果内联数据无效")
		}
		meta := trimmed[len("data:"):comma]
		if parsedMIME := strings.TrimSpace(strings.Split(meta, ";")[0]); parsedMIME != "" {
			mimeType = parsedMIME
		}
		encoded := strings.TrimSpace(trimmed[comma+1:])
		if strings.Contains(strings.ToLower(meta), ";base64") {
			src = base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded))
		} else {
			decoded, err := url.QueryUnescape(encoded)
			if err != nil {
				return nil, "", errors.New("生成结果内联数据无效")
			}
			src = strings.NewReader(decoded)
		}
	} else {
		src = base64.NewDecoder(base64.StdEncoding, strings.NewReader(trimmed))
	}
	streamFile, err := storagesvc.StreamToTempFile(src, maxBytes, "workflow-result")
	if err != nil {
		if errors.Is(err, storagesvc.ErrMediaStreamLimitExceeded) {
			return nil, "", fmt.Errorf("生成结果超过单文件 %dMB 限制", maxBytes>>20)
		}
		return nil, "", errors.New("生成结果内联数据无效")
	}
	if streamFile.Size <= 0 {
		streamFile.CloseAndRemove()
		return nil, "", errors.New("生成结果内联数据无效")
	}
	if mimeType == "" {
		mimeType = strings.TrimSpace(strings.Split(http.DetectContentType(streamFile.Head), ";")[0])
	}
	return streamFile, mimeType, nil
}

func (rewrite *resultRewrite) collapseMediaMap(item map[string]any) error {
	if url, _ := item["url"].(string); generationsvc.DurableResultReference(url) {
		rewrite.rememberStorage(item, url)
	}
	if !generationsvc.HasDurableMedia(item) {
		if rewrite.storeFile != nil {
			if payload, mime, ok := embeddedFieldRawPayload(item); ok {
				meta := generationsvc.ResultMediaMeta{
					Width:      generationsvc.MapInt(item, "width"),
					Height:     generationsvc.MapInt(item, "height"),
					DurationMs: generationsvc.MapInt64(item, "durationMs"),
				}
				ref, err := rewrite.storePayload(payload, mime, nil, meta)
				if err != nil {
					return err
				}
				if _, exists := item["url"]; !exists || !generationsvc.DurableResultReference(generationsvc.MapString(item, "url")) {
					item["url"] = ref.Url
				}
				if !generationsvc.DurableResultReference(generationsvc.MapString(item, "storageKey")) && ref.StorageKey != "" {
					item["storageKey"] = ref.StorageKey
				}
				generationsvc.ApplyStoredMediaMeta(item, ref)
			}
		} else if payload, mime, data, ok := generationsvc.EmbeddedFieldPayload(item); ok {
			meta := generationsvc.ResultMediaMeta{
				Width:      generationsvc.MapInt(item, "width"),
				Height:     generationsvc.MapInt(item, "height"),
				DurationMs: generationsvc.MapInt64(item, "durationMs"),
			}
			ref, err := rewrite.storePayload(payload, mime, data, meta)
			if err != nil {
				return err
			}
			if _, exists := item["url"]; !exists || !generationsvc.DurableResultReference(generationsvc.MapString(item, "url")) {
				item["url"] = ref.Url
			}
			if !generationsvc.DurableResultReference(generationsvc.MapString(item, "storageKey")) && ref.StorageKey != "" {
				item["storageKey"] = ref.StorageKey
			}
			generationsvc.ApplyStoredMediaMeta(item, ref)
		}
	}
	for _, key := range []string{"dataUrl", "b64_json", "binary_data_base64"} {
		delete(item, key)
	}
	rewrite.rememberStorage(item, generationsvc.MapString(item, "url"))
	return nil
}

func embeddedFieldRawPayload(item map[string]any) (string, string, bool) {
	mimeHint := generationsvc.MapString(item, "mimeType")
	for _, key := range []string{"dataUrl", "url", "b64_json", "binary_data_base64"} {
		raw := strings.TrimSpace(generationsvc.MapString(item, key))
		if raw == "" {
			continue
		}
		if key == "url" && !generationsvc.EmbeddedResultString(raw) {
			continue
		}
		return raw, mimeHint, true
	}
	return "", "", false
}

func (rewrite *resultRewrite) rememberStorage(item map[string]any, url string) {
	if generationsvc.DurableResultReference(generationsvc.MapString(item, "storageKey")) || url == "" {
		return
	}
	if ref, ok := rewrite.cache[url]; ok && ref.StorageKey != "" {
		item["storageKey"] = ref.StorageKey
		generationsvc.ApplyStoredMediaMeta(item, ref)
	}
}

func (rewrite *resultRewrite) storePayload(payload, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
	if ref, ok := rewrite.cache[payload]; ok {
		return ref, nil
	}
	if rewrite.storeFile != nil {
		streamFile, detectedMIME, err := streamWorkflowPayloadToTempFile(payload, mime, rewrite.maxBytes)
		if err != nil {
			return generationsvc.StoredResultRef{}, err
		}
		defer streamFile.CloseAndRemove()
		mime = kernel.FirstNonBlankRaw(mime, detectedMIME)
		ref, err := rewrite.storeFile(rewrite.ctx, rewrite.task, mime, streamFile, meta)
		if err != nil {
			return generationsvc.StoredResultRef{}, err
		}
		if !generationsvc.DurableResultReference(ref.Url) && !generationsvc.DurableResultReference(ref.StorageKey) {
			return generationsvc.StoredResultRef{}, errors.New("生成结果没有存储引用")
		}
		if ref.Url == "" {
			ref.Url = ref.StorageKey
		}
		rewrite.cache[payload] = ref
		if ref.Url != payload {
			rewrite.cache[ref.Url] = ref
		}
		return ref, nil
	}
	if data == nil {
		parsedMime, parsed, ok := generationsvc.DecodeResultDataURL(payload)
		if !ok {
			raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
			if err != nil || len(raw) == 0 {
				return generationsvc.StoredResultRef{}, errors.New("生成结果内联数据无效")
			}
			parsed = raw
			parsedMime = mime
		}
		mime = kernel.FirstNonBlankRaw(mime, parsedMime)
		data = parsed
	}
	if rewrite.store == nil {
		return generationsvc.StoredResultRef{}, errors.New("生成结果无法保存为存储引用")
	}
	ref, err := rewrite.store(rewrite.ctx, rewrite.task, mime, data, meta)
	if err != nil {
		return generationsvc.StoredResultRef{}, err
	}
	if !generationsvc.DurableResultReference(ref.Url) && !generationsvc.DurableResultReference(ref.StorageKey) {
		return generationsvc.StoredResultRef{}, errors.New("生成结果没有存储引用")
	}
	if ref.Url == "" {
		ref.Url = ref.StorageKey
	}
	rewrite.cache[payload] = ref
	if ref.Url != payload {
		rewrite.cache[ref.Url] = ref
	}
	return ref, nil
}
