package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"strings"
)

// resultMediaStore 把内联生成结果落成 durable 引用，并带回规格元数据（影策同构）。
type ResultMediaStore func(ctx context.Context, task *generationdto.Task, mime string, data []byte, meta ResultMediaMeta) (StoredResultRef, error)

type ResultMediaMeta struct {
	Width      int
	Height     int
	DurationMs int64
}

type StoredResultRef struct {
	Url        string
	StorageKey string
	Bytes      int64
	MimeType   string
	Width      int
	Height     int
	DurationMs int64
}

// applyStoredMediaMeta 对齐影策：落库后把规格写回结果项，供前端角标 / 素材 / 台账使用。
func ApplyStoredMediaMeta(item map[string]any, ref StoredResultRef) {
	if ref.Bytes > 0 {
		item["bytes"] = ref.Bytes
	}
	if strings.TrimSpace(ref.MimeType) != "" {
		item["mimeType"] = ref.MimeType
	}
	if ref.Width > 0 {
		item["width"] = ref.Width
	}
	if ref.Height > 0 {
		item["height"] = ref.Height
	}
	if ref.DurationMs > 0 {
		item["durationMs"] = ref.DurationMs
	}
}

func HasDurableMedia(item map[string]any) bool {
	for _, key := range []string{"url", "image_url", "video_url", "audio_url", "storageKey", "resourceId"} {
		if DurableResultReference(MapString(item, key)) {
			return true
		}
	}
	return false
}

func EmbeddedFieldPayload(item map[string]any) (payload, mime string, data []byte, ok bool) {
	for _, key := range []string{"dataUrl", "url", "image_url", "video_url", "audio_url"} {
		value := MapString(item, key)
		if !EmbeddedResultString(value) {
			continue
		}
		parsedMime, parsed, decoded := DecodeResultDataURL(value)
		if !decoded {
			return "", "", nil, false
		}
		return value, parsedMime, parsed, true
	}
	for _, key := range []string{"b64_json", "binary_data_base64"} {
		value := MapString(item, key)
		if value == "" {
			continue
		}
		parsed, err := base64.StdEncoding.DecodeString(value)
		if err != nil || len(parsed) == 0 {
			return "", "", nil, false
		}
		return value, "application/octet-stream", parsed, true
	}
	return "", "", nil, false
}

func EmbeddedResultField(key string) bool {
	switch key {
	case "dataUrl", "b64_json", "binary_data_base64":
		return true
	default:
		return false
	}
}

func EmbeddedResultString(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	lower := strings.ToLower(value)
	return strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:")
}

func DurableResultReference(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || EmbeddedResultString(value) {
		return false
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(value, "/api/resources/") {
		return true
	}
	for _, prefix := range []string{"image:", "file:", "video:", "resource:", "comfy:"} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func DecodeResultDataURL(value string) (string, []byte, bool) {
	value = strings.TrimSpace(value)
	header, payload, ok := strings.Cut(value, ",")
	if !ok || !strings.HasPrefix(strings.ToLower(header), "data:") || !strings.Contains(strings.ToLower(header), ";base64") {
		return "", nil, false
	}
	mime := header[len("data:"):]
	if index := strings.LastIndex(strings.ToLower(mime), ";base64"); index >= 0 {
		mime = mime[:index]
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
	if err != nil || len(data) == 0 || int64(len(data)) > MaxProtocolResponseBytes {
		return "", nil, false
	}
	return strings.TrimSpace(strings.Split(mime, ";")[0]), data, true
}

func RejectEmbeddedResultPayload(value any) error {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if EmbeddedResultField(key) {
				return errors.New("任务结果不能保存 data URL 或 base64")
			}
			if err := RejectEmbeddedResultPayload(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range item {
			if err := RejectEmbeddedResultPayload(child); err != nil {
				return err
			}
		}
	case string:
		if EmbeddedResultString(item) || longBase64Text(item) {
			return errors.New("任务结果不能保存 data URL 或 base64")
		}
	}
	return nil
}

func longBase64Text(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) < 512 {
		return false
	}
	for _, char := range value {
		switch {
		case char >= 'A' && char <= 'Z', char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '+', char == '/', char == '=', char == '\n', char == '\r':
		default:
			return false
		}
	}
	return true
}

func MapInt(item map[string]any, key string) int {
	switch value := item[key].(type) {
	case int:
		if value > 0 {
			return value
		}
	case int64:
		if value > 0 {
			return int(value)
		}
	case float64:
		if value > 0 {
			return int(value)
		}
	case json.Number:
		n, err := value.Int64()
		if err == nil && n > 0 {
			return int(n)
		}
	}
	return 0
}

func MapInt64(item map[string]any, key string) int64 {
	switch value := item[key].(type) {
	case int:
		if value > 0 {
			return int64(value)
		}
	case int64:
		if value > 0 {
			return value
		}
	case float64:
		if value > 0 {
			return int64(value)
		}
	case json.Number:
		n, err := value.Int64()
		if err == nil && n > 0 {
			return n
		}
	}
	return 0
}
