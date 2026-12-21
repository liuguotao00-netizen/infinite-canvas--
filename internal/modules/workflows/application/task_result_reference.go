package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	kernel "mfncanvas/internal/platform/kernel"

	generationsvc "mfncanvas/internal/modules/generation/service"

	"strings"
)

type WorkflowResultMediaStore func(ctx context.Context, task *generationsvc.WorkflowTaskRecord, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error)

type resultRewrite struct {
	ctx   context.Context
	task  *generationsvc.WorkflowTaskRecord
	store WorkflowResultMediaStore
	cache map[string]generationsvc.StoredResultRef
}

// taskResultReferencesOnly 把将要写入 result_json 的结果收成 http(s)、站内文件地址或存储键。
// data URL / base64 会先交给存储；存不下就失败，不能原样落库。
// 落库后把 width/height/bytes/mimeType/durationMs 写回结果图（对齐影策 persistGeneratedMedia）。
func TaskResultReferencesOnly(ctx context.Context, task *generationsvc.WorkflowTaskRecord, result map[string]any, store WorkflowResultMediaStore) (map[string]any, error) {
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
	rewrite := &resultRewrite{ctx: ctx, task: task, store: store, cache: map[string]generationsvc.StoredResultRef{}}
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

func (rewrite *resultRewrite) collapseMediaMap(item map[string]any) error {
	if url, _ := item["url"].(string); generationsvc.DurableResultReference(url) {
		rewrite.rememberStorage(item, url)
	}
	if !generationsvc.HasDurableMedia(item) {
		if payload, mime, data, ok := generationsvc.EmbeddedFieldPayload(item); ok {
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
