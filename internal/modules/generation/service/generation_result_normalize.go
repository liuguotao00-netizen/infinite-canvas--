package service

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	"strings"
)

type GenerationMediaItem struct {
	MediaType  string
	DataUrl    string
	StorageKey string
	Width      int
	Height     int
	DurationMs int64
	Bytes      int64
	MimeType   string
	Extra      map[string]any
}

func GenerationResultMode(task *generationdto.Task, result map[string]any) string {
	if mode := strings.TrimSpace(TaskResultString(result, "mode")); mode != "" {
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

func MediaMaps(items []GenerationMediaItem) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, mediaItemToMap(item, true))
	}
	return out
}

func mediaItemToMap(item GenerationMediaItem, includeType bool) map[string]any {
	out := CloneStringAnyMap(item.Extra)
	if includeType && item.MediaType != "" {
		out["mediaType"] = item.MediaType
	}
	if item.DataUrl != "" {
		out["dataUrl"] = item.DataUrl
	}
	if item.StorageKey != "" {
		out["storageKey"] = item.StorageKey
	}
	out["width"] = item.Width
	out["height"] = item.Height
	out["durationMs"] = item.DurationMs
	if item.Bytes > 0 {
		out["bytes"] = item.Bytes
	}
	if item.MimeType != "" {
		out["mimeType"] = item.MimeType
	}
	return out
}

func DeleteRootMediaScatterKeys(out map[string]any) {
	for _, key := range []string{"url", "urls", "image_urls", "image_url", "video_url", "audio_url", "storageKey", "mimeType", "bytes", "width", "height", "durationMs"} {
		delete(out, key)
	}
}

func CloneStringAnyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
