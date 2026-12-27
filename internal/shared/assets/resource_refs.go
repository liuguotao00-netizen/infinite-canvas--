package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
)

const (
	// MaxResourceReferenceIDLen 对齐 resource_references.resource_id (varchar 64) 物理列长上限。
	MaxResourceReferenceIDLen = 64
	// maxResourceReferenceOwnerIDLen 对齐 resource_references.owner_id (varchar 80) 物理列长上限。
	maxResourceReferenceOwnerIDLen = 80
)

// ExtractResourceIDsFromTexts 从一段或多段 JSON/文本中提取全部合法的存储资源 ID（去重且有序）：
// 支持 JSON 中 resourceId/resource_id/resourceKey/resource_key 字段值，以及任意字符串中的
// resource:<id> 与 /api/resources/<id> 形态；遇到非 JSON 或损坏 JSON 自动退化为带字符边界的文本扫描，
// 确保损坏文档不会丢失资源引用保护。
func ExtractResourceIDsFromTexts(texts ...string) []string {
	found := map[string]struct{}{}
	for _, raw := range texts {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if (trimmed[0] == '{' || trimmed[0] == '[') && collectFromJSON(trimmed, found) {
			continue
		}
		collectResourceIDsFromText(trimmed, found)
	}
	return sortedKeys(found)
}

// ExtractResourceIDsFromDirectValues 从直接字段值（如 cover_storage_key、image_id、video_id）提取资源 ID：
// 既识别 resource:<id> 与 /api/resources/<id> 前缀，也接受直接存放的合法资源 ID 字符串。
func ExtractResourceIDsFromDirectValues(values ...string) []string {
	found := map[string]struct{}{}
	for _, raw := range values {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		before := len(found)
		collectResourceIDsFromText(trimmed, found)
		if len(found) == before {
			if id := validResourceReferenceID(trimmed); id != "" {
				found[id] = struct{}{}
			}
		}
	}
	return sortedKeys(found)
}

// CanvasProjectReferenceOwnerID 把复合主键 (owner_key, canvas_id) 规范化为不超过 80 字符的 owner_id，
// 防止不同用户的同名画布 ID 在 resource_references 中互相覆盖。
func CanvasProjectReferenceOwnerID(ownerKey, canvasID string) string {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	if ownerKey == "" && canvasID == "" {
		return ""
	}
	combined := ownerKey + "/" + canvasID
	if len(combined) <= maxResourceReferenceOwnerIDLen && !strings.HasPrefix(combined, "h:") {
		return combined
	}
	sum := sha256.Sum256([]byte(ownerKey + "\x00" + canvasID))
	return "h:" + hex.EncodeToString(sum[:])
}

// ParseCanvasProjectReferenceOwnerID 反向拆分非哈希形式的 canvas_project owner_id。
func ParseCanvasProjectReferenceOwnerID(ownerID string) (ownerKey, canvasID string, ok bool) {
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" || strings.HasPrefix(ownerID, "h:") {
		return "", "", false
	}
	left, right, found := strings.Cut(ownerID, "/")
	if !found || right == "" {
		return "", "", false
	}
	return left, right, true
}

func collectFromJSON(trimmed string, into map[string]struct{}) bool {
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return false
	}
	collectJSONResourceIDs(value, into)
	return true
}

func collectJSONResourceIDs(value any, into map[string]struct{}) {
	switch item := value.(type) {
	case string:
		collectResourceIDsFromText(item, into)
	case []any:
		for _, child := range item {
			collectJSONResourceIDs(child, into)
		}
	case map[string]any:
		for key, child := range item {
			if isResourceIDJSONKey(key) {
				if text, ok := child.(string); ok {
					if id := validResourceReferenceID(text); id != "" {
						into[id] = struct{}{}
					}
				}
			}
			collectJSONResourceIDs(child, into)
		}
	}
}

func collectResourceIDsFromText(text string, into map[string]struct{}) {
	if text == "" {
		return
	}
	for _, prefix := range []string{"resource:", "/api/resources/"} {
		offset := 0
		for {
			index := strings.Index(text[offset:], prefix)
			if index < 0 {
				break
			}
			start := offset + index + len(prefix)
			end := start
			for end < len(text) && isResourceIDByte(text[end]) {
				end++
			}
			if id := validResourceReferenceID(text[start:end]); id != "" {
				into[id] = struct{}{}
			}
			offset = start
		}
	}
}

func isResourceIDJSONKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "resourceid", "resource_id", "resourcekey", "resource_key":
		return true
	default:
		return false
	}
}

func validResourceReferenceID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > MaxResourceReferenceIDLen {
		return ""
	}
	for i := 0; i < len(value); i++ {
		if !isResourceIDByte(value[i]) {
			return ""
		}
	}
	return value
}

func isResourceIDByte(value byte) bool {
	return (value >= 'a' && value <= 'z') || (value >= 'A' && value <= 'Z') ||
		(value >= '0' && value <= '9') || value == '-' || value == '_'
}

func sortedKeys(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
