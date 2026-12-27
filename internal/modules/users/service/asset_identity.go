package service

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	assetResourceIDPattern      = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	assetResourceUUIDPattern    = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	assetResourceFilePattern    = regexp.MustCompile(`/api/resources/([^/?#]+)/file(?:[?#]|$)`)
	assetLocalMediaKeyPattern   = regexp.MustCompile(`^(?:image|file|video|audio|asset-media|generation-(?:image|video|audio)):`)
	assetStableKeyPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+=-]{0,511}$`)
	assetVolatileQueryKeyRegexp = regexp.MustCompile(`(?i)^(?:x-(?:amz|tos|oss|goog)-.*|signature|sig|sign|expires?(?:in)?|expiry|token|access[_-]?token|auth|authorization|credential|security[_-]?token|policy|key[_-]?pair[_-]?id|ossaccesskeyid|awsaccesskeyid|googleaccessid|q-(?:sign-algorithm|ak|sign-time|key-time|header-list|url-param-list|signature)|timestamp|date|nonce)$`)
)

// AssetPrimaryResourceKey 提取并规范化素材 payload 的主媒体稳定资源键（文本素材与临时数据返回空串）。
func AssetPrimaryResourceKey(payload string) string {
	if strings.TrimSpace(payload) == "" {
		return ""
	}
	var root map[string]any
	if json.Unmarshal([]byte(payload), &root) != nil || root == nil {
		return ""
	}
	kind := strings.ToLower(strings.TrimSpace(stringField(root["kind"])))
	if kind == "text" {
		return ""
	}
	return assetPrimaryResourceKey(kind, root)
}

// NormalizeAssetMediaResourceKey 将素材资源标识规范化为稳定资源键（resource:<id> 或去签名后的 HTTP(S) URL）。
func NormalizeAssetMediaResourceKey(value string) string {
	return normalizeAssetMediaResourceKey(value)
}

// AssetIdentitySearchToken 从规范资源键提取用于数据库预筛的稳定检索令牌。
func AssetIdentitySearchToken(canonicalKey string) string {
	return assetIdentitySearchToken(canonicalKey)
}

// AssetRegistrationIdentity 返回素材在当前账号内登记的规范幂等身份与数据库预筛令牌。
// 身份由主媒体稳定资源键（resource:<id> 或去除签名参数后的 URL）与任务/输出元数据组成：
// 同账号同资源身份（同任务同输出）的并发登记只保留一份素材；文本素材与临时预览不参与去重。
func AssetRegistrationIdentity(payload string) (string, string, bool) {
	if strings.TrimSpace(payload) == "" {
		return "", "", false
	}
	var root map[string]any
	if json.Unmarshal([]byte(payload), &root) != nil || root == nil {
		return "", "", false
	}
	kind := strings.ToLower(strings.TrimSpace(stringField(root["kind"])))
	if kind == "text" {
		return "", "", false
	}
	canonicalKey := assetPrimaryResourceKey(kind, root)
	if canonicalKey == "" {
		return "", "", false
	}
	identity := canonicalKey
	if taskID, outputIndex, hasTask := assetTaskOutputIdentity(root); hasTask {
		identity += "\x00task:" + taskID + "\x00out:" + strconv.Itoa(outputIndex)
	}
	return identity, assetIdentitySearchToken(canonicalKey), true
}

func assetPrimaryResourceKey(kind string, root map[string]any) string {
	data, _ := root["data"].(map[string]any)
	metadata, _ := root["metadata"].(map[string]any)
	candidates := make([]string, 0, 3)
	if data != nil {
		candidates = append(candidates, stringField(data["storageKey"]))
	}
	if metadata != nil {
		candidates = append(candidates, stringField(metadata["resourceKey"]))
	}
	if data != nil {
		if kind == "image" {
			candidates = append(candidates, stringField(data["dataUrl"]))
		} else {
			candidates = append(candidates, stringField(data["url"]))
		}
	}
	for _, candidate := range candidates {
		if key := normalizeAssetMediaResourceKey(candidate); key != "" {
			return key
		}
	}
	return ""
}

func assetTaskOutputIdentity(root map[string]any) (string, int, bool) {
	metadata, _ := root["metadata"].(map[string]any)
	if metadata == nil {
		return "", 0, false
	}
	taskID := strings.TrimSpace(stringField(metadata["taskId"]))
	outputIndex, hasOutput := nonNegativeIntField(metadata["outputIndex"])
	if receipt, ok := metadata["deliveryReceipt"].(map[string]any); ok {
		receiptTaskID := strings.TrimSpace(stringField(receipt["taskId"]))
		if receiptIndex, ok := nonNegativeIntField(receipt["outputIndex"]); ok && (receiptTaskID == "" || taskID == "" || receiptTaskID == taskID) {
			if !hasOutput {
				outputIndex, hasOutput = receiptIndex, true
			}
			if taskID == "" {
				taskID = receiptTaskID
			}
		}
	}
	if !hasOutput {
		if layer, ok := metadata["imageLayer"].(map[string]any); ok {
			if layerIndex, ok := nonNegativeIntField(layer["outputIndex"]); ok {
				outputIndex, hasOutput = layerIndex, true
			}
		}
	}
	// 输出序号只接受显式任务输出元数据（outputIndex/deliveryReceipt/imageLayer）；
	// 缺失时按输出 0，绝不从节点 ID 后缀推断，避免同任务同资源被节点命名拆成多个素材。
	if taskID == "" {
		return "", 0, false
	}
	if !hasOutput {
		outputIndex = 0
	}
	return taskID, outputIndex, true
}

func normalizeAssetMediaResourceKey(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "blob:") || strings.HasPrefix(lower, "data:") {
		return ""
	}
	if strings.HasPrefix(raw, "resource:") {
		id := raw[len("resource:"):]
		if index := strings.IndexAny(id, "?#"); index >= 0 {
			id = id[:index]
		}
		id = strings.TrimSpace(id)
		if id == "" {
			return ""
		}
		return "resource:" + id
	}
	if assetResourceIDPattern.MatchString(raw) || assetResourceUUIDPattern.MatchString(raw) {
		return "resource:" + strings.ToLower(raw)
	}
	if matched := assetResourceFilePattern.FindStringSubmatch(raw); len(matched) > 1 {
		id := matched[1]
		if decoded, err := url.PathUnescape(id); err == nil {
			id = decoded
		}
		if id != "" {
			return "resource:" + id
		}
	}
	if assetLocalMediaKeyPattern.MatchString(raw) {
		if index := strings.IndexAny(raw, "?#"); index >= 0 {
			raw = raw[:index]
		}
		return raw
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return normalizeAssetHTTPMediaKey(raw)
	}
	if strings.HasPrefix(raw, "/") && !strings.ContainsAny(raw, " \t\r\n") {
		path := raw
		if index := strings.IndexAny(path, "?#"); index >= 0 {
			path = path[:index]
		}
		if len(path) > 1 {
			return path
		}
		return ""
	}
	if assetStableKeyPattern.MatchString(raw) && strings.ContainsAny(raw, ":/") {
		if index := strings.IndexAny(raw, "?#"); index >= 0 {
			raw = raw[:index]
		}
		return raw
	}
	return ""
}

func normalizeAssetHTTPMediaKey(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	query := parsed.Query()
	stable := url.Values{}
	for key, values := range query {
		if assetVolatileQueryKey(key) {
			continue
		}
		sorted := append([]string(nil), values...)
		sort.Strings(sorted)
		for _, item := range sorted {
			stable.Add(key, item)
		}
	}
	canonical := scheme + "://" + strings.ToLower(parsed.Host) + path
	if encoded := stable.Encode(); encoded != "" {
		canonical += "?" + encoded
	}
	return canonical
}

func assetVolatileQueryKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	return assetVolatileQueryKeyRegexp.MatchString(normalized) || strings.Contains(normalized, "signature") || strings.HasSuffix(normalized, "token")
}

func assetIdentitySearchToken(canonicalKey string) string {
	if strings.HasPrefix(canonicalKey, "resource:") {
		return strings.TrimPrefix(canonicalKey, "resource:")
	}
	lower := strings.ToLower(canonicalKey)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if parsed, err := url.Parse(canonicalKey); err == nil {
			if path := parsed.EscapedPath(); path != "" && path != "/" {
				return path
			}
			if parsed.Host != "" {
				return parsed.Host
			}
		}
	}
	return canonicalKey
}

func stringField(value any) string {
	text, _ := value.(string)
	return text
}

func nonNegativeIntField(value any) (int, bool) {
	switch item := value.(type) {
	case float64:
		if item >= 0 && item == float64(int(item)) && item <= float64(1<<31-1) {
			return int(item), true
		}
	case int:
		if item >= 0 {
			return item, true
		}
	case int64:
		if item >= 0 {
			return int(item), true
		}
	}
	return 0, false
}
