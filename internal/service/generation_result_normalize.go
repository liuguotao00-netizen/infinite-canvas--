package service

import (
	"strings"

	"mfncanvas/internal/model"
)

// normalizeGenerationResult 把 durable 结果收成 media[] 真相。
// 散落根键 url / image_urls 等收进 media 后删除，不再投影 images/video/audio。
func normalizeGenerationResult(task *model.Task, result map[string]any) (map[string]any, error) {
	if result == nil {
		result = map[string]any{}
	}
	out := cloneStringAnyMap(result)
	mode := generationResultMode(task, out)
	if mode == "text" || mode == "" {
		deleteRootMediaScatterKeys(out)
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

	media, err := collectGenerationMedia(task, out, mode)
	if err != nil {
		return nil, err
	}
	out["mode"] = mode
	out["media"] = mediaMaps(media)
	delete(out, "images")
	delete(out, "video")
	delete(out, "audio")
	delete(out, "audios")
	deleteRootMediaScatterKeys(out)
	return out, nil
}

type generationMediaItem struct {
	mediaType  string
	dataUrl    string
	storageKey string
	width      int
	height     int
	durationMs int64
	bytes      int64
	mimeType   string
	extra      map[string]any
}

func generationResultMode(task *model.Task, result map[string]any) string {
	if mode := strings.TrimSpace(taskResultString(result, "mode")); mode != "" {
		return mode
	}
	if task != nil {
		switch {
		case strings.Contains(task.Type, "video"):
			return "video"
		case strings.Contains(task.Type, "audio"):
			return "audio"
		case strings.Contains(task.Type, "image"):
			return "image"
		case task.Type == "canvas_text" || strings.Contains(task.Type, "text"):
			return "text"
		}
	}
	return ""
}

func collectGenerationMedia(task *model.Task, result map[string]any, mode string) ([]generationMediaItem, error) {
	if raw, ok := result["media"].([]any); ok && len(raw) > 0 {
		items := make([]generationMediaItem, 0, len(raw))
		for _, entry := range raw {
			itemMap, _ := entry.(map[string]any)
			if itemMap == nil {
				continue
			}
			item, err := mediaItemFromMap(task, itemMap, firstNonEmpty(taskResultString(itemMap, "mediaType"), mode))
			if err != nil {
				return nil, err
			}
			if item.dataUrl == "" && item.storageKey == "" {
				continue
			}
			items = append(items, item)
		}
		if len(items) > 0 {
			return items, nil
		}
	}

	// 禁止把 images/video/audio 当第二套读入真相；仅从 media[] 或落库前散落键收一次。
	urls, _ := taskResultMediaURLs(result, mode)
	items := make([]generationMediaItem, 0, len(urls))
	rootMeta := map[string]any{
		"storageKey": result["storageKey"],
		"mimeType":   result["mimeType"],
		"bytes":      result["bytes"],
		"width":      result["width"],
		"height":     result["height"],
		"durationMs": result["durationMs"],
	}
	for index, url := range urls {
		itemMap := cloneStringAnyMap(rootMeta)
		itemMap["url"] = url
		itemMap["dataUrl"] = url
		if index > 0 {
			delete(itemMap, "storageKey")
		}
		item, err := mediaItemFromMap(task, itemMap, mode)
		if err != nil {
			return nil, err
		}
		if item.dataUrl == "" && item.storageKey == "" {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func mediaItemFromMap(task *model.Task, item map[string]any, mediaType string) (generationMediaItem, error) {
	mediaType = strings.TrimSpace(mediaType)
	dataURL := firstNonEmpty(taskResultString(item, "dataUrl"), taskResultString(item, "url"))
	storageKey := taskResultString(item, "storageKey")
	if storageKey == "" {
		if id := ParseResourceID(dataURL); id != "" {
			storageKey = ResourceStorageKey(id)
		}
	}
	width := mapInt(item, "width")
	height := mapInt(item, "height")
	durationMs := mapInt64(item, "durationMs")
	bytes := mapInt64(item, "bytes")
	mimeType := taskResultString(item, "mimeType")

	if id := firstNonEmpty(ParseResourceID(storageKey), ParseResourceID(dataURL)); id != "" {
		userID := ""
		if task != nil {
			userID = task.UserID
		}
		if resource, err := GetReadyResource(userID, id); err == nil {
			if storageKey == "" {
				storageKey = ResourceStorageKey(resource.ID)
			}
			if dataURL == "" {
				dataURL = ResourceFileURL(resource.ID)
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

	extra := map[string]any{}
	for key, value := range item {
		switch key {
		case "mediaType", "dataUrl", "url", "storageKey", "width", "height", "durationMs", "bytes", "mimeType":
			continue
		default:
			extra[key] = value
		}
	}
	return generationMediaItem{
		mediaType: mediaType, dataUrl: dataURL, storageKey: storageKey,
		width: width, height: height, durationMs: durationMs, bytes: bytes, mimeType: mimeType, extra: extra,
	}, nil
}

func mediaMaps(items []generationMediaItem) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, mediaItemToMap(item, true))
	}
	return out
}

func mediaItemToMap(item generationMediaItem, includeType bool) map[string]any {
	out := cloneStringAnyMap(item.extra)
	if includeType && item.mediaType != "" {
		out["mediaType"] = item.mediaType
	}
	if item.dataUrl != "" {
		out["dataUrl"] = item.dataUrl
	}
	if item.storageKey != "" {
		out["storageKey"] = item.storageKey
	}
	out["width"] = item.width
	out["height"] = item.height
	out["durationMs"] = item.durationMs
	if item.bytes > 0 {
		out["bytes"] = item.bytes
	}
	if item.mimeType != "" {
		out["mimeType"] = item.mimeType
	}
	return out
}

func deleteRootMediaScatterKeys(out map[string]any) {
	for _, key := range []string{"url", "urls", "image_urls", "image_url", "video_url", "audio_url", "storageKey", "mimeType", "bytes", "width", "height", "durationMs"} {
		delete(out, key)
	}
}

func cloneStringAnyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
