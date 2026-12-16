package service

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"mfncanvas/internal/model"
)

type resultMediaStore func(task *model.Task, mime string, data []byte) (string, string, error)

type storedResultRef struct {
	url        string
	storageKey string
}

type resultRewrite struct {
	task  *model.Task
	store resultMediaStore
	cache map[string]storedResultRef
}

// taskResultReferencesOnly 把将要写入 result_json 的结果收成 http(s)、站内文件地址或存储键。
// data URL / base64 会先交给存储；存不下就失败，不能原样落库。
func taskResultReferencesOnly(task *model.Task, result map[string]any, store resultMediaStore) (map[string]any, error) {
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
	rewrite := &resultRewrite{task: task, store: store, cache: map[string]storedResultRef{}}
	cleaned, err := rewrite.value(payload)
	if err != nil {
		return nil, err
	}
	if err := rejectEmbeddedResultPayload(cleaned); err != nil {
		return nil, err
	}
	out, _ := cleaned.(map[string]any)
	if out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func storeTaskResultMedia(task *model.Task, mime string, data []byte) (string, string, error) {
	if task == nil || strings.TrimSpace(task.UserID) == "" {
		return "", "", errors.New("生成结果无法保存为存储引用")
	}
	if len(data) == 0 || int64(len(data)) > maxProtocolResponseBytes {
		return "", "", errors.New("生成结果无法保存为存储引用")
	}
	mime = strings.TrimSpace(strings.Split(mime, ";")[0])
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	// 影策同构：生成结果走 Resource（无 OSS 默认本机），不再依赖 StorageObject 门禁。
	stored, err := StoreGeneratedResource(task.UserID, mime, data, 0, 0, 0)
	if err != nil {
		return "", "", err
	}
	if !durableResultReference(stored.URL) && !durableResultReference(stored.StorageKey) {
		return "", "", errors.New("生成结果没有存储引用")
	}
	return stored.URL, stored.StorageKey, nil
}

func (rewrite *resultRewrite) value(value any) (any, error) {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if embeddedResultField(key) {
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
		if !embeddedResultString(item) {
			return item, nil
		}
		url, _, err := rewrite.storePayload(item, "", nil)
		if err != nil {
			return nil, err
		}
		return url, nil
	default:
		return value, nil
	}
}

func (rewrite *resultRewrite) collapseMediaMap(item map[string]any) error {
	if url, _ := item["url"].(string); durableResultReference(url) {
		rewrite.rememberStorage(item, url)
	}
	if !hasDurableMedia(item) {
		if payload, mime, data, ok := embeddedFieldPayload(item); ok {
			url, storageKey, err := rewrite.storePayload(payload, mime, data)
			if err != nil {
				return err
			}
			if _, exists := item["url"]; !exists || !durableResultReference(mapString(item, "url")) {
				item["url"] = url
			}
			if !durableResultReference(mapString(item, "storageKey")) && storageKey != "" {
				item["storageKey"] = storageKey
			}
		}
	}
	for _, key := range []string{"dataUrl", "b64_json", "binary_data_base64"} {
		delete(item, key)
	}
	rewrite.rememberStorage(item, mapString(item, "url"))
	return nil
}

func (rewrite *resultRewrite) rememberStorage(item map[string]any, url string) {
	if durableResultReference(mapString(item, "storageKey")) || url == "" {
		return
	}
	if ref, ok := rewrite.cache[url]; ok && ref.storageKey != "" {
		item["storageKey"] = ref.storageKey
	}
}

func (rewrite *resultRewrite) storePayload(payload, mime string, data []byte) (string, string, error) {
	if ref, ok := rewrite.cache[payload]; ok {
		return ref.url, ref.storageKey, nil
	}
	if data == nil {
		parsedMime, parsed, ok := decodeResultDataURL(payload)
		if !ok {
			raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
			if err != nil || len(raw) == 0 {
				return "", "", errors.New("生成结果内联数据无效")
			}
			parsed = raw
			parsedMime = mime
		}
		mime = firstNonEmpty(mime, parsedMime)
		data = parsed
	}
	if rewrite.store == nil {
		return "", "", errors.New("生成结果无法保存为存储引用")
	}
	url, storageKey, err := rewrite.store(rewrite.task, mime, data)
	if err != nil {
		return "", "", err
	}
	if !durableResultReference(url) && !durableResultReference(storageKey) {
		return "", "", errors.New("生成结果没有存储引用")
	}
	if url == "" {
		url = storageKey
	}
	rewrite.cache[payload] = storedResultRef{url: url, storageKey: storageKey}
	if url != payload {
		rewrite.cache[url] = storedResultRef{url: url, storageKey: storageKey}
	}
	return url, storageKey, nil
}

func hasDurableMedia(item map[string]any) bool {
	for _, key := range []string{"url", "image_url", "video_url", "audio_url", "storageKey", "resourceId"} {
		if durableResultReference(mapString(item, key)) {
			return true
		}
	}
	return false
}

func embeddedFieldPayload(item map[string]any) (payload, mime string, data []byte, ok bool) {
	for _, key := range []string{"dataUrl", "url", "image_url", "video_url", "audio_url"} {
		value := mapString(item, key)
		if !embeddedResultString(value) {
			continue
		}
		parsedMime, parsed, decoded := decodeResultDataURL(value)
		if !decoded {
			return "", "", nil, false
		}
		return value, parsedMime, parsed, true
	}
	for _, key := range []string{"b64_json", "binary_data_base64"} {
		value := mapString(item, key)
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

func embeddedResultField(key string) bool {
	switch key {
	case "dataUrl", "b64_json", "binary_data_base64":
		return true
	default:
		return false
	}
}

func embeddedResultString(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	lower := strings.ToLower(value)
	return strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:")
}

func durableResultReference(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || embeddedResultString(value) {
		return false
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(value, "/api/files/") || strings.HasPrefix(value, "/api/resources/") {
		return true
	}
	for _, prefix := range []string{"server:", "image:", "file:", "video:", "resource:", "comfy:"} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func decodeResultDataURL(value string) (string, []byte, bool) {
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
	if err != nil || len(data) == 0 || int64(len(data)) > maxProtocolResponseBytes {
		return "", nil, false
	}
	return strings.TrimSpace(strings.Split(mime, ";")[0]), data, true
}

func rejectEmbeddedResultPayload(value any) error {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if embeddedResultField(key) {
				return errors.New("任务结果不能保存 data URL 或 base64")
			}
			if err := rejectEmbeddedResultPayload(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range item {
			if err := rejectEmbeddedResultPayload(child); err != nil {
				return err
			}
		}
	case string:
		if embeddedResultString(item) || longBase64Text(item) {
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
