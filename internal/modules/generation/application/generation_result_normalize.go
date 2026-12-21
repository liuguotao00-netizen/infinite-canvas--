package application

import (
	"strings"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storageservice "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// normalizeGenerationResult 把 durable 结果收成 media[] 真相。
func (svc Service) normalizeGenerationResult(store *gorm.DB, task *generationdto.Task, result map[string]any) (map[string]any, error) {
	if result == nil {
		result = map[string]any{}
	}
	out := generationsvc.CloneStringAnyMap(result)
	mode := generationsvc.GenerationResultMode(task, out)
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
	media, err := svc.collectGenerationMedia(store, task, out, mode)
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

func (svc Service) collectGenerationMedia(store *gorm.DB, task *generationdto.Task, result map[string]any, mode string) ([]generationsvc.GenerationMediaItem, error) {
	if raw, ok := result["media"].([]any); ok && len(raw) > 0 {
		items := make([]generationsvc.GenerationMediaItem, 0, len(raw))
		for _, entry := range raw {
			itemMap, _ := entry.(map[string]any)
			if itemMap == nil {
				continue
			}
			item, err := svc.mediaItemFromMap(store, task, itemMap, kernel.FirstNonBlankRaw(generationsvc.TaskResultString(itemMap, "mediaType"), mode))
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
	urls, _ := TaskResultMediaURLs(result, mode)
	items := make([]generationsvc.GenerationMediaItem, 0, len(urls))
	rootMeta := map[string]any{
		"storageKey": result["storageKey"],
		"mimeType":   result["mimeType"],
		"bytes":      result["bytes"],
		"width":      result["width"],
		"height":     result["height"],
		"durationMs": result["durationMs"],
	}
	for index, rawURL := range urls {
		itemMap := generationsvc.CloneStringAnyMap(rootMeta)
		itemMap["url"] = rawURL
		itemMap["dataUrl"] = rawURL
		if index > 0 {
			delete(itemMap, "storageKey")
		}
		item, err := svc.mediaItemFromMap(store, task, itemMap, mode)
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

func (svc Service) mediaItemFromMap(store *gorm.DB, task *generationdto.Task, item map[string]any, mediaType string) (generationsvc.GenerationMediaItem, error) {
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
		if task != nil {
			userID = task.UserID
		}
		if svc.deps.Storage.GetReadyResource != nil {
			if resource, err := svc.deps.Storage.GetReadyResource(store, userID, id); err == nil {
				if storageKey == "" {
					storageKey = generesourceStorageKey(resource)
				}
				if dataURL == "" {
					dataURL = generesourceFileURL(resource)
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

func generesourceStorageKey(resource generationdto.ReadyResource) string {
	if strings.TrimSpace(resource.StorageKey) != "" {
		return resource.StorageKey
	}
	if resource.ID != "" {
		return storageservice.ResourceStorageKey(resource.ID)
	}
	return ""
}

func generesourceFileURL(resource generationdto.ReadyResource) string {
	if strings.TrimSpace(resource.URL) != "" {
		return resource.URL
	}
	if resource.ID != "" {
		return storageservice.ResourceFileURL(resource.ID)
	}
	return ""
}
