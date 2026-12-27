package application

import (
	"strings"

	"gorm.io/gorm"

	generationsvc "mfncanvas/internal/modules/generation/service"
	storageservice "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func workflowResultMode(record *generationsvc.WorkflowTaskRecord, result map[string]any) string {
	if mode := strings.TrimSpace(generationsvc.TaskResultString(result, "mode")); mode != "" {
		return mode
	}
	if record != nil {
		switch {
		case strings.Contains(record.Type, "video"):
			return "video"
		case strings.Contains(record.Type, "audio"):
			return "audio"
		case strings.Contains(record.Type, "image"):
			return "image"
		case record.Type == "canvas_text" || strings.Contains(record.Type, "text"):
			return "text"
		}
	}
	return ""
}

func taskResultMediaURLs(result map[string]any, mode string) ([]string, string) {
	media, _ := result["media"].([]any)
	out := make([]string, 0, len(media))
	kind := mode
	for _, entry := range media {
		item, _ := entry.(map[string]any)
		if item == nil {
			continue
		}
		if mediaType := strings.TrimSpace(generationsvc.TaskResultString(item, "mediaType")); mediaType != "" {
			kind = mediaType
		}
		for _, key := range []string{"dataUrl", "url", "storageKey"} {
			if value := strings.TrimSpace(generationsvc.TaskResultString(item, key)); value != "" {
				out = append(out, value)
				break
			}
		}
	}
	return out, kind
}

// normalizeGenerationResult 把 durable 结果收成 media[] 真相。
// 散落根键 url / image_urls 等收进 media 后删除，不再投影 images/video/audio。
func (svc Service) normalizeGenerationResult(store *gorm.DB, record *generationsvc.WorkflowTaskRecord, result map[string]any) (map[string]any, error) {
	if result == nil {
		result = map[string]any{}
	}
	out := generationsvc.CloneStringAnyMap(result)
	mode := workflowResultMode(record, out)
	if mode == "text" || mode == "" {
		generationsvc.DeleteRootMediaScatterKeys(out)
		if mode == "text" {
			out["mode"] = "text"
		}
		delete(out, "media")
		delete(out, "images")
		delete(out, "video")
		delete(out, "audio")
		delete(out, "audios")
		return out, nil
	}
	media, err := svc.collectGenerationMedia(store, record, out, mode)
	if err != nil {
		return nil, err
	}
	out["mode"] = mode
	out["media"] = generationsvc.MediaMaps(media)
	delete(out, "images")
	delete(out, "video")
	delete(out, "audio")
	delete(out, "audios")
	generationsvc.DeleteRootMediaScatterKeys(out)
	return out, nil
}

func (svc Service) collectGenerationMedia(store *gorm.DB, record *generationsvc.WorkflowTaskRecord, result map[string]any, mode string) ([]generationsvc.GenerationMediaItem, error) {
	if raw, ok := result["media"].([]any); ok && len(raw) > 0 {
		items := make([]generationsvc.GenerationMediaItem, 0, len(raw))
		for _, entry := range raw {
			itemMap, _ := entry.(map[string]any)
			if itemMap == nil {
				continue
			}
			item, err := svc.mediaItemFromMap(store, record, itemMap, kernel.FirstNonBlankRaw(generationsvc.TaskResultString(itemMap, "mediaType"), mode))
			if err != nil {
				return nil, err
			}
			if item.DataUrl == "" && item.StorageKey == "" {
				continue
			}
			items = append(items, item)
		}
		if len(items) > 0 {
			return items, nil
		}
	}
	urls, _ := taskResultMediaURLs(result, mode)
	items := make([]generationsvc.GenerationMediaItem, 0, len(urls))
	rootMeta := map[string]any{
		"storageKey": result["storageKey"],
		"mimeType":   result["mimeType"],
		"bytes":      result["bytes"],
		"width":      result["width"],
		"height":     result["height"],
		"durationMs": result["durationMs"],
	}
	for index, url := range urls {
		itemMap := generationsvc.CloneStringAnyMap(rootMeta)
		itemMap["url"] = url
		itemMap["dataUrl"] = url
		if index > 0 {
			delete(itemMap, "storageKey")
		}
		item, err := svc.mediaItemFromMap(store, record, itemMap, mode)
		if err != nil {
			return nil, err
		}
		if item.DataUrl == "" && item.StorageKey == "" {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (svc Service) mediaItemFromMap(store *gorm.DB, record *generationsvc.WorkflowTaskRecord, item map[string]any, mediaType string) (generationsvc.GenerationMediaItem, error) {
	mediaType = strings.TrimSpace(mediaType)
	dataURL := kernel.FirstNonBlankRaw(generationsvc.TaskResultString(item, "dataUrl"), generationsvc.TaskResultString(item, "url"))
	storageKey := generationsvc.TaskResultString(item, "storageKey")
	if storageKey == "" {
		if id := storageservice.ParseResourceID(dataURL); id != "" {
			storageKey = storageservice.ResourceStorageKey(id)
		}
	}
	width := generationsvc.MapInt(item, "width")
	height := generationsvc.MapInt(item, "height")
	durationMs := generationsvc.MapInt64(item, "durationMs")
	bytes := generationsvc.MapInt64(item, "bytes")
	mimeType := generationsvc.TaskResultString(item, "mimeType")

	if id := kernel.FirstNonBlankRaw(storageservice.ParseResourceID(storageKey), storageservice.ParseResourceID(dataURL)); id != "" {
		userID := ""
		if record != nil {
			userID = record.UserID
		}
		if svc.deps.GetReadyResourceMeta != nil {
			if resource, err := svc.deps.GetReadyResourceMeta(store, userID, id); err == nil {
				if storageKey == "" {
					storageKey = storageservice.ResourceStorageKey(resource.ID)
				}
				if dataURL == "" {
					dataURL = storageservice.ResourceFileURL(resource.ID)
				}
				if width <= 0 {
					width = resource.Width
				}
				if height <= 0 {
					height = resource.Height
				}
				if durationMs <= 0 {
					durationMs = resource.DurationMs
				}
				if bytes <= 0 {
					bytes = resource.Size
				}
				if mimeType == "" {
					mimeType = resource.MimeType
				}
			}
		}
	}
	extra := map[string]any{}
	for key, value := range item {
		switch key {
		case "mediaType", "dataUrl", "url", "storageKey", "width", "height", "durationMs", "bytes", "mimeType":
			continue
		default:
			extra[key] = value
		}
	}
	return generationsvc.GenerationMediaItem{
		MediaType: mediaType, DataUrl: dataURL, StorageKey: storageKey,
		Width: width, Height: height, DurationMs: durationMs, Bytes: bytes, MimeType: mimeType, Extra: extra,
	}, nil
}
