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
		maps := make([]map[string]any, 0, len(raw))
		for _, entry := range raw {
			if itemMap, _ := entry.(map[string]any); itemMap != nil {
				maps = append(maps, itemMap)
			}
		}
		preloaded := svc.preloadReadyResourcesForMediaMaps(store, task, maps)
		items := make([]generationsvc.GenerationMediaItem, 0, len(maps))
		for _, itemMap := range maps {
			item, err := svc.mediaItemFromMap(store, task, itemMap, kernel.FirstNonBlankRaw(generationsvc.TaskResultString(itemMap, "mediaType"), mode), preloaded)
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
	rootMeta := map[string]any{
		"storageKey": result["storageKey"],
		"mimeType":   result["mimeType"],
		"bytes":      result["bytes"],
		"width":      result["width"],
		"height":     result["height"],
		"durationMs": result["durationMs"],
	}
	maps := make([]map[string]any, 0, len(urls))
	for index, rawURL := range urls {
		itemMap := generationsvc.CloneStringAnyMap(rootMeta)
		itemMap["url"] = rawURL
		itemMap["dataUrl"] = rawURL
		if index > 0 {
			delete(itemMap, "storageKey")
		}
		maps = append(maps, itemMap)
	}
	preloaded := svc.preloadReadyResourcesForMediaMaps(store, task, maps)
	items := make([]generationsvc.GenerationMediaItem, 0, len(maps))
	for _, itemMap := range maps {
		item, err := svc.mediaItemFromMap(store, task, itemMap, mode, preloaded)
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

// preloadReadyResourcesForMediaMaps 一次性批量预读多产物引用的就绪资源，消除归一化循环 N+1。
func (svc Service) preloadReadyResourcesForMediaMaps(store *gorm.DB, task *generationdto.Task, items []map[string]any) map[string]generationdto.ReadyResource {
	if svc.deps.Storage.BatchGetReadyResources == nil || task == nil || strings.TrimSpace(task.UserID) == "" || len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		dataURL := kernel.FirstNonBlankRaw(generationsvc.TaskResultString(item, "dataUrl"), generationsvc.TaskResultString(item, "url"))
		storageKey := generationsvc.TaskResultString(item, "storageKey")
		if id := kernel.FirstNonBlankRaw(storageservice.ParseResourceID(storageKey), storageservice.ParseResourceID(dataURL)); id != "" {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	loaded, err := svc.deps.Storage.BatchGetReadyResources(store, task.UserID, ids)
	if err != nil {
		return nil
	}
	return loaded
}

func (svc Service) mediaItemFromMap(store *gorm.DB, task *generationdto.Task, item map[string]any, mediaType string, preloaded map[string]generationdto.ReadyResource) (generationsvc.GenerationMediaItem, error) {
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
		var (
			resource generationdto.ReadyResource
			ok       bool
		)
		if preloaded != nil {
			resource, ok = preloaded[id]
		} else if svc.deps.Storage.GetReadyResource != nil {
			userID := ""
			if task != nil {
				userID = task.UserID
			}
			if loaded, err := svc.deps.Storage.GetReadyResource(store, userID, id); err == nil {
				resource, ok = loaded, true
			}
		}
		if ok {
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
