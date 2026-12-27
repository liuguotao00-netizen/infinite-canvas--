package service

import (
	"encoding/json"
	"sort"
	"strings"

	storageservice "mfncanvas/internal/modules/storage/service"
)

// AssetPrimaryResourceIDs 提取素材主媒体资源 ID（不含封面 coverUrl），用于替换/归档/删除时的反向引用校验。
// 支持 data.storageKey/url/dataUrl、metadata.resourceKey 与根级同名字段，以及显式 resourceId。
func AssetPrimaryResourceIDs(payload string) []string {
	if strings.TrimSpace(payload) == "" {
		return nil
	}
	var raw any
	if json.Unmarshal([]byte(payload), &raw) != nil {
		return nil
	}
	root, _ := raw.(map[string]any)
	if root == nil {
		return nil
	}
	ids := map[string]struct{}{}
	collectAssetResourceFields(root, ids)
	if data, ok := root["data"].(map[string]any); ok {
		collectAssetResourceFields(data, ids)
	}
	if metadata, ok := root["metadata"].(map[string]any); ok {
		collectAssetResourceFields(metadata, ids)
	}
	result := make([]string, 0, len(ids))
	for id := range ids {
		result = append(result, id)
	}
	sort.Strings(result)
	return result
}

// AssetPrimaryTextContent 返回文本素材的主内容（data.content）；非文本素材或格式异常返回 false。
func AssetPrimaryTextContent(payload string) (string, bool) {
	if strings.TrimSpace(payload) == "" {
		return "", false
	}
	var raw any
	if json.Unmarshal([]byte(payload), &raw) != nil {
		return "", false
	}
	root, _ := raw.(map[string]any)
	if root == nil {
		return "", false
	}
	kind, _ := root["kind"].(string)
	if strings.ToLower(strings.TrimSpace(kind)) != "text" {
		return "", false
	}
	if data, ok := root["data"].(map[string]any); ok {
		if content, ok := data["content"].(string); ok {
			return content, true
		}
	}
	if content, ok := root["content"].(string); ok {
		return content, true
	}
	return "", true
}

func collectAssetResourceFields(object map[string]any, into map[string]struct{}) {
	for key, value := range object {
		lower := strings.ToLower(strings.TrimSpace(key))
		text, ok := value.(string)
		if !ok {
			continue
		}
		switch lower {
		case "resourceid", "resource_id":
			if id := storageservice.ValidResourceID(text); id != "" {
				into[id] = struct{}{}
			}
		case "storagekey", "url", "dataurl", "resourcekey", "originalurl", "sourceurl":
			if id := storageservice.ParseResourceID(text); id != "" {
				into[id] = struct{}{}
			}
		}
	}
}
