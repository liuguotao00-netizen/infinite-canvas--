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

// ExtractResourceIDsFromAny 直接从已解析的内存 JSON 值树（map[string]any / []any / []map[string]any / string）
// 提取全部合法的存储资源 ID（去重且有序），与 ExtractResourceIDsFromTexts 共用同一套键名与文本匹配规则，
// 避免高频写路径重复执行 json.Unmarshal。
func ExtractResourceIDsFromAny(value any) []string {
	if value == nil {
		return nil
	}
	found := map[string]struct{}{}
	collectJSONResourceIDs(value, found)
	return sortedKeys(found)
}

// RewriteResourceIDsInAny 按与 ExtractResourceIDsFromAny 完全一致的键名与全串多匹配规则，
// 递归将内存 JSON 值树中的源资源 ID 精确替换为目标新资源 ID（不原地篡改入参容器，保留 Markdown 标点不误伤正文）。
func RewriteResourceIDsInAny(value any, replacements map[string]string) any {
	if value == nil || len(replacements) == 0 {
		return value
	}
	return rewriteJSONResourceIDs(value, replacements)
}

// StripResourceRefsInText 从任意文本或 Markdown 中精准剥离命中 removeIDs 的 resource:<id> 与
// /api/resources/<id>...（含可选 http(s)://host 前缀与 /file?query#frag 后缀）片段，
// 完整保留同一段文本中其余正文、中文/Markdown 标点与健康资源 URL。
func StripResourceRefsInText(text string, removeIDs map[string]struct{}) (string, bool) {
	if text == "" || len(removeIDs) == 0 {
		return text, false
	}
	const (
		prefixScheme = "resource:"
		prefixAPI    = "/api/resources/"
	)
	var sb strings.Builder
	lastFlushed := 0
	changed := false
	for i := 0; i < len(text); {
		prefix := ""
		if strings.HasPrefix(text[i:], prefixScheme) {
			prefix = prefixScheme
		} else if strings.HasPrefix(text[i:], prefixAPI) {
			prefix = prefixAPI
		}
		if prefix == "" {
			i++
			continue
		}
		idStart := i + len(prefix)
		idEnd := idStart
		for idEnd < len(text) && isResourceIDByte(text[idEnd]) {
			idEnd++
		}
		id := validResourceReferenceID(text[idStart:idEnd])
		if id == "" {
			i = idEnd
			continue
		}
		if _, remove := removeIDs[id]; !remove {
			i = idEnd
			continue
		}
		spanStart := i
		spanEnd := idEnd
		if prefix == prefixAPI {
			spanStart = expandHTTPOriginPrefix(text, lastFlushed, i)
			spanEnd = scanResourceURLSuffixEnd(text, idEnd)
		}
		if !changed {
			sb.Grow(len(text))
			changed = true
		}
		if spanStart > lastFlushed {
			sb.WriteString(text[lastFlushed:spanStart])
		}
		lastFlushed = spanEnd
		i = spanEnd
	}
	if !changed {
		return text, false
	}
	sb.WriteString(text[lastFlushed:])
	return sb.String(), true
}

func expandHTTPOriginPrefix(text string, limit, slashIdx int) int {
	pos := slashIdx
	for pos > limit && isURLAuthorityHostByte(text[pos-1]) {
		pos--
	}
	if pos == slashIdx {
		return slashIdx
	}
	for _, scheme := range []string{"https://", "http://"} {
		if pos-len(scheme) >= limit && strings.EqualFold(text[pos-len(scheme):pos], scheme) {
			return pos - len(scheme)
		}
	}
	return slashIdx
}

func isURLAuthorityHostByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') || b == '.' || b == '-' || b == ':'
}

func scanResourceURLSuffixEnd(text string, idEnd int) int {
	if idEnd >= len(text) {
		return idEnd
	}
	first := text[idEnd]
	if first != '/' && first != '?' && first != '#' {
		return idEnd
	}
	end := idEnd
	for end < len(text) && isResourceURLSuffixByte(text[end]) {
		end++
	}
	for end > idEnd && (text[end-1] == '.' || text[end-1] == '!') {
		end--
	}
	return end
}

func isResourceURLSuffixByte(b byte) bool {
	if b <= 0x20 || b >= 0x7f {
		return false
	}
	switch b {
	case '"', '\'', '`', '(', ')', '[', ']', '{', '}', '<', '>', ',', ';', '\\':
		return false
	default:
		return true
	}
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
	case []string:
		for _, child := range item {
			collectResourceIDsFromText(child, into)
		}
	case []any:
		for _, child := range item {
			collectJSONResourceIDs(child, into)
		}
	case []map[string]any:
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

func rewriteJSONResourceIDs(value any, replacements map[string]string) any {
	switch item := value.(type) {
	case string:
		return rewriteResourceIDsInText(item, replacements)
	case []string:
		out := make([]string, len(item))
		for i, child := range item {
			out[i] = rewriteResourceIDsInText(child, replacements)
		}
		return out
	case []any:
		out := make([]any, len(item))
		for i, child := range item {
			out[i] = rewriteJSONResourceIDs(child, replacements)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(item))
		for i, child := range item {
			if child == nil {
				continue
			}
			if rewritten, ok := rewriteJSONResourceIDs(child, replacements).(map[string]any); ok {
				out[i] = rewritten
			}
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(item))
		for key, child := range item {
			if isResourceIDJSONKey(key) {
				if text, ok := child.(string); ok {
					if id := validResourceReferenceID(text); id != "" {
						if newID, matched := replacements[id]; matched && strings.TrimSpace(newID) != "" {
							out[key] = strings.TrimSpace(newID)
							continue
						}
						out[key] = text
						continue
					}
					out[key] = rewriteResourceIDsInText(text, replacements)
					continue
				}
			}
			out[key] = rewriteJSONResourceIDs(child, replacements)
		}
		return out
	default:
		return value
	}
}

func rewriteResourceIDsInText(text string, replacements map[string]string) string {
	if text == "" || len(replacements) == 0 {
		return text
	}
	const (
		prefixScheme = "resource:"
		prefixAPI    = "/api/resources/"
	)
	var sb strings.Builder
	lastFlushed := 0
	replaced := false
	for i := 0; i < len(text); {
		prefix := ""
		if strings.HasPrefix(text[i:], prefixScheme) {
			prefix = prefixScheme
		} else if strings.HasPrefix(text[i:], prefixAPI) {
			prefix = prefixAPI
		}
		if prefix == "" {
			i++
			continue
		}
		start := i + len(prefix)
		end := start
		for end < len(text) && isResourceIDByte(text[end]) {
			end++
		}
		if oldID := validResourceReferenceID(text[start:end]); oldID != "" {
			if newID, ok := replacements[oldID]; ok && strings.TrimSpace(newID) != "" {
				if !replaced {
					sb.Grow(len(text))
					replaced = true
				}
				sb.WriteString(text[lastFlushed:start])
				sb.WriteString(strings.TrimSpace(newID))
				lastFlushed = end
			}
		}
		i = end
	}
	if !replaced {
		return text
	}
	sb.WriteString(text[lastFlushed:])
	return sb.String()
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
