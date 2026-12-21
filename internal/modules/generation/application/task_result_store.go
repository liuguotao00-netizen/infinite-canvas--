package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
)

type resultRewrite struct {
	ctx   context.Context
	task  *generationdto.Task
	store generationsvc.ResultMediaStore
	cache map[string]generationsvc.StoredResultRef
}

// taskResultReferencesOnly 把将要写入 result_json 的结果收成 http(s)、站内文件地址或存储键。
// data URL / base64 会先交给存储；存不下就失败，不能原样落库。
// 落库后把 width/height/bytes/mimeType/durationMs 写回结果图（对齐影策 persistGeneratedMedia）。
func taskResultReferencesOnly(ctx context.Context, task *generationdto.Task, result map[string]any, store generationsvc.ResultMediaStore) (map[string]any, error) {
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

func (svc Service) storeTaskResultMedia(ctx context.Context, store *gorm.DB, task *generationdto.Task, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
	if task == nil || strings.TrimSpace(task.UserID) == "" || svc.deps.Storage.StoreGeneratedResource == nil {
		return generationsvc.StoredResultRef{}, errors.New("生成结果无法保存为存储引用")
	}
	limit, err := svc.generatedFileByteLimit(store)
	if err != nil {
		return generationsvc.StoredResultRef{}, err
	}
	if len(data) == 0 {
		return generationsvc.StoredResultRef{}, errors.New("生成结果内容为空")
	}
	if int64(len(data)) > limit {
		return generationsvc.StoredResultRef{}, fmt.Errorf("生成结果超过单文件 %dMB 限制", limit>>20)
	}
	mime = strings.TrimSpace(strings.Split(mime, ";")[0])
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	stored, err := svc.deps.Storage.StoreGeneratedResource(ctx, store, task.UserID, mime, data, meta.Width, meta.Height, meta.DurationMs)
	if err != nil {
		return generationsvc.StoredResultRef{}, err
	}
	if !generationsvc.DurableResultReference(stored.URL) && !generationsvc.DurableResultReference(stored.StorageKey) {
		return generationsvc.StoredResultRef{}, errors.New("生成结果没有存储引用")
	}
	return generationsvc.StoredResultRef{
		Url: stored.URL, StorageKey: stored.StorageKey, Bytes: stored.Bytes, MimeType: stored.MimeType,
		Width: stored.Width, Height: stored.Height, DurationMs: stored.DurationMs,
	}, nil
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
	if dataURL := generationsvc.MapString(item, "dataUrl"); dataURL != "" && generationsvc.DurableResultReference(dataURL) && !generationsvc.DurableResultReference(generationsvc.MapString(item, "url")) {
		item["url"] = dataURL
	}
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

// registerGenerationAssets 仅媒体恢复时把 media[] 登记进个人库；普通成功由前端物化写入。行已存在则跳过。
func (svc Service) registerGenerationAssets(store *gorm.DB, task *generationdto.Task, result map[string]any) error {
	if task == nil || strings.TrimSpace(task.UserID) == "" {
		return errors.New("生成素材登记缺少用户")
	}
	if task.Type == "canvas_text" || generationsvc.GenerationResultMode(task, result) == "text" {
		return nil
	}
	rawMedia, _ := result["media"].([]any)
	if len(rawMedia) == 0 {
		return nil
	}
	mediaCount := 0
	for _, entry := range rawMedia {
		item, _ := entry.(map[string]any)
		if item == nil {
			continue
		}
		kind := strings.TrimSpace(generationsvc.TaskResultString(item, "mediaType"))
		if kind == "image" || kind == "video" || kind == "audio" {
			mediaCount++
		}
	}
	for index, entry := range rawMedia {
		item, _ := entry.(map[string]any)
		if item == nil {
			continue
		}
		kind := strings.TrimSpace(generationsvc.TaskResultString(item, "mediaType"))
		if kind != "image" && kind != "video" && kind != "audio" {
			continue
		}
		storageKey := generationsvc.TaskResultString(item, "storageKey")
		dataURL := kernel.FirstNonBlankRaw(generationsvc.TaskResultString(item, "dataUrl"), generationsvc.TaskResultString(item, "url"))
		resourceID := kernel.FirstNonBlankRaw(storagesvc.ParseResourceID(storageKey), storagesvc.ParseResourceID(dataURL))
		if resourceID == "" || svc.deps.Storage.GetReadyResource == nil {
			return errors.New("生成素材缺少 resource 引用")
		}
		resource, err := svc.deps.Storage.GetReadyResource(store, task.UserID, resourceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("作品文件尚未保存完成")
			}
			return err
		}
		effectKey := generationsvc.GenerationMediaEffectKey(task.ID, index)
		assetID := generationsvc.GenerationMediaAssetID(task.ID, index)
		if svc.deps.Storage.SaveGenerationAsset == nil {
			continue
		}
		url := resource.URL
		if url == "" && resource.ID != "" {
			url = "/api/resources/" + resource.ID + "/file"
		}
		data := map[string]any{
			"storageKey": resource.StorageKey,
			"mimeType":   resource.MimeType,
			"bytes":      resource.Size,
			"width":      resource.Width,
			"height":     resource.Height,
			"durationMs": resource.DurationMs,
		}
		if kind == "image" {
			data["dataUrl"] = url
		} else {
			data["url"] = url
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		title := generationsvc.GenerationMediaAssetTitle(task, kind, index, mediaCount)
		payload := map[string]any{
			"id":        assetID,
			"kind":      kind,
			"category":  "material",
			"status":    "confirmed",
			"source":    "生成任务",
			"title":     title,
			"coverUrl":  url,
			"tags":      []string{"生成"},
			"createdAt": now,
			"updatedAt": now,
			"data":      data,
			"metadata": map[string]any{
				"source":              "generation-task",
				"generationEffectKey": effectKey,
				"taskId":              task.ID,
				"outputIndex":         index,
			},
		}
		if generation := generationAssetMetadata(task); len(generation) > 0 {
			payload["generation"] = generation
		}
		if _, err := json.Marshal(payload); err != nil {
			return err
		}
		if utf8.RuneCountInString(assetID) > 80 {
			return errors.New("素材 ID 不能超过 80 个字符")
		}
		if err := svc.deps.Storage.SaveGenerationAsset(store, task.UserID, assetID, kind, title, url, payload); err != nil {
			return err
		}
	}
	return nil
}

func generationAssetMetadata(task *generationdto.Task) map[string]any {
	if task == nil {
		return nil
	}
	input := generationsvc.ParseTaskInputMap(task.InputJSON)
	config, _ := input["config"].(map[string]any)
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	pick := func(keys ...string) string {
		for _, key := range keys {
			if config != nil {
				if value := generationsvc.TaskResultString(config, key); value != "" {
					return value
				}
			}
			if value := generationsvc.TaskResultString(input, key); value != "" {
				return value
			}
		}
		return ""
	}
	generation := map[string]any{}
	setString := func(key, value string) {
		if text := strings.TrimSpace(value); text != "" {
			generation[key] = text
		}
	}
	setBool := func(key, value string) {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1":
			generation[key] = true
		case "false", "0":
			generation[key] = false
		}
	}
	setString("model", kernel.FirstNonBlankRaw(task.Model, pick("model", "videoModel", "imageModel"), exec.ModelKey))
	setString("apiMode", pick("apiMode"))
	setString("size", kernel.FirstNonBlankRaw(pick("size"), exec.Size))
	setString("quality", pick("quality"))
	setString("imageResolution", pick("imageResolution"))
	setString("vquality", pick("vquality"))
	setString("videoSeconds", kernel.FirstNonBlankRaw(pick("videoSeconds"), exec.VideoSeconds))
	setBool("generateAudio", pick("videoGenerateAudio", "generateAudio"))
	setBool("watermark", pick("videoWatermark", "watermark"))
	if count := pick("count"); count != "" {
		if n, ok := generationsvc.TaskJSONInt(count); ok && n >= 1 {
			generation["count"] = n
		}
	}
	if task.StartedAt != nil && task.CompletedAt != nil && !task.CompletedAt.Before(*task.StartedAt) {
		if duration := task.CompletedAt.Sub(*task.StartedAt).Milliseconds(); duration > 0 {
			generation["durationMs"] = duration
		}
	} else if !task.CreatedAt.IsZero() && !task.UpdatedAt.IsZero() && task.UpdatedAt.After(task.CreatedAt) {
		if duration := task.UpdatedAt.Sub(task.CreatedAt).Milliseconds(); duration > 0 {
			generation["durationMs"] = duration
		}
	}
	return generation
}
