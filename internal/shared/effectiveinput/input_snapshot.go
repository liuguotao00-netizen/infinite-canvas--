package effectiveinput

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"mfncanvas/internal/shared/anchorcard"
)

// InputSnapshotEntry 描述生成结果消费的单条有效输入槽位，与前端 CanvasGenerationInputSnapshotEntry 一一对应。
type InputSnapshotEntry struct {
	Role       string `json:"role"`
	Order      int    `json:"order"`
	Kind       string `json:"kind"`
	NodeID     string `json:"nodeId,omitempty"`
	ResourceID string `json:"resourceId,omitempty"`
	Resolution string `json:"resolution"`
	Text       string `json:"text,omitempty"`
}

// InputSnapshot 描述节点生成结果产生时消费的完整有效输入快照，与前端 CanvasGenerationInputSnapshot 同源。
type InputSnapshot struct {
	Fingerprint string               `json:"fingerprint"`
	Entries     []InputSnapshotEntry `json:"entries"`
	Prompt      string               `json:"prompt"`
	Model       string               `json:"model,omitempty"`
	Parameters  string               `json:"parameters,omitempty"`
}

// Map 将快照转换为规范 JSON map，便于写入画布节点 metadata.inputSnapshot。
func (s *InputSnapshot) Map() map[string]any {
	if s == nil {
		return nil
	}
	entries := make([]any, 0, len(s.Entries))
	for _, entry := range s.Entries {
		item := map[string]any{
			"role":       entry.Role,
			"order":      entry.Order,
			"kind":       entry.Kind,
			"resolution": entry.Resolution,
		}
		if entry.NodeID != "" {
			item["nodeId"] = entry.NodeID
		}
		if entry.ResourceID != "" {
			item["resourceId"] = entry.ResourceID
		}
		if entry.Kind == "text" && entry.Text != "" {
			item["text"] = entry.Text
		}
		entries = append(entries, item)
	}
	out := map[string]any{
		"fingerprint": s.Fingerprint,
		"entries":     entries,
		"prompt":      s.Prompt,
	}
	if s.Model != "" {
		out["model"] = s.Model
	}
	if s.Parameters != "" {
		out["parameters"] = s.Parameters
	}
	return out
}

var (
	resourceIDHexPattern    = regexp.MustCompile(`(?i)^[0-9a-f]{32}$`)
	resourceUUIDPattern     = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	resourceFileIDPattern   = regexp.MustCompile(`/api/resources/([^/?#]+)/file(?:[?#]|$)`)
	localMediaKeyPattern    = regexp.MustCompile(`^(?:image|file|video|audio|asset-media|generation-(?:image|video|audio)):`)
	ephemeralMediaPattern   = regexp.MustCompile(`(?i)^(?:blob:|data:)`)
	signedQueryKeyPattern   = regexp.MustCompile(`(?i)^(?:x-(?:amz|tos|oss|goog)-.*|signature|sig|sign|expires?(?:in)?|expiry|token|access[_-]?token|auth|authorization|credential|security[_-]?token|policy|key[_-]?pair[_-]?id|ossaccesskeyid|awsaccesskeyid|googleaccessid|q-(?:sign-algorithm|ak|sign-time|key-time|header-list|url-param-list|signature)|timestamp|date|nonce)$`)
	stableResourceKeyRegexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+=-]{0,511}$`)
	nodeMentionOnlyPattern  = regexp.MustCompile(`@\[node:([^\]]+)\]`)
)

func isVolatileMediaQueryKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	return signedQueryKeyPattern.MatchString(normalized) || strings.Contains(normalized, "signature") || strings.HasSuffix(normalized, "token")
}

func normalizeHTTPMediaResourceKey(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return ""
	}
	type pair struct {
		k string
		v string
	}
	var stable []pair
	for k, vals := range parsed.Query() {
		if isVolatileMediaQueryKey(k) {
			continue
		}
		for _, v := range vals {
			stable = append(stable, pair{k: k, v: v})
		}
	}
	sort.Slice(stable, func(i, j int) bool {
		if stable[i].k != stable[j].k {
			return stable[i].k < stable[j].k
		}
		return stable[i].v < stable[j].v
	})
	origin := scheme + "://" + parsed.Host
	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	if len(stable) == 0 {
		return origin + path
	}
	var buf strings.Builder
	for i, p := range stable {
		if i > 0 {
			buf.WriteByte('&')
		}
		buf.WriteString(url.QueryEscape(p.k))
		buf.WriteByte('=')
		buf.WriteString(url.QueryEscape(p.v))
	}
	return origin + path + "?" + buf.String()
}

// NormalizeMediaResourceKey 与前端 normalizeCanvasMediaResourceKey 保持一致，归一化媒体节点稳定资源键。
func NormalizeMediaResourceKey(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" || ephemeralMediaPattern.MatchString(raw) {
		return ""
	}
	if strings.HasPrefix(raw, "resource:") {
		rest := strings.TrimPrefix(raw, "resource:")
		if idx := strings.IndexAny(rest, "?#"); idx >= 0 {
			rest = rest[:idx]
		}
		rest = strings.TrimSpace(rest)
		if rest != "" {
			return "resource:" + rest
		}
		return ""
	}
	if resourceIDHexPattern.MatchString(raw) || resourceUUIDPattern.MatchString(raw) {
		return "resource:" + strings.ToLower(raw)
	}
	if match := resourceFileIDPattern.FindStringSubmatch(raw); len(match) > 1 && match[1] != "" {
		if decoded, err := url.PathUnescape(match[1]); err == nil && decoded != "" {
			return "resource:" + decoded
		}
		return "resource:" + match[1]
	}
	if localMediaKeyPattern.MatchString(raw) {
		if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
			return raw[:idx]
		}
		return raw
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return normalizeHTTPMediaResourceKey(raw)
	}
	if strings.HasPrefix(raw, "/") && !strings.ContainsAny(raw, " \t\r\n") {
		path := raw
		if idx := strings.IndexAny(path, "?#"); idx >= 0 {
			path = path[:idx]
		}
		if len(path) > 1 {
			return path
		}
		return ""
	}
	if stableResourceKeyRegexp.MatchString(raw) && strings.ContainsAny(raw, ":/") {
		if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
			return raw[:idx]
		}
		return raw
	}
	return ""
}

// BuildNodeInputSnapshot 基于当前画布节点、连线与目标节点元数据构造与前端 node-dependencies.ts 完全同源的输入快照。
func BuildNodeInputSnapshot(nodes, connections []map[string]any, targetNode map[string]any) *InputSnapshot {
	if targetNode == nil {
		return nil
	}
	nodeID := rawString(targetNode["id"])
	if nodeID == "" {
		return nil
	}
	byID := make(map[string]map[string]any, len(nodes))
	for _, n := range nodes {
		if id := rawString(n["id"]); id != "" {
			byID[id] = n
		}
	}
	seen := map[string]bool{nodeID: true}
	candidates := make([]Candidate, 0)
	addNode := func(candidateNode map[string]any) {
		if candidateNode == nil {
			return
		}
		cid := rawString(candidateNode["id"])
		if cid == "" || seen[cid] {
			return
		}
		seen[cid] = true
		if candidate, ok := candidateFromNode(candidateNode); ok {
			candidates = append(candidates, candidate)
		}
	}
	for _, conn := range connections {
		if rawString(conn["toNodeId"]) == nodeID {
			addNode(byID[rawString(conn["fromNodeId"])])
		}
	}
	prompt := nodePromptOf(targetNode)
	for _, match := range nodeMentionOnlyPattern.FindAllStringSubmatch(prompt, -1) {
		if len(match) > 1 {
			addNode(byID[match[1]])
		}
	}

	meta := mapOf(targetNode["metadata"])
	spec := specFromMetadata(meta)
	nodeType := rawString(targetNode["type"])
	videoRefMode := ""
	if nodeType == "video" {
		if mode := rawString(meta["videoReferenceMode"]); mode == "text" || mode == "frames" {
			videoRefMode = mode
		}
	}
	resolved := Resolve(Request{
		Prompt:             prompt,
		Candidates:         candidates,
		Spec:               spec,
		FirstFrameNodeID:   rawString(meta["firstFrameNodeId"]),
		LastFrameNodeID:    rawString(meta["lastFrameNodeId"]),
		VideoReferenceMode: videoRefMode,
	})

	entries := make([]InputSnapshotEntry, 0, len(resolved.References))
	for _, ref := range resolved.References {
		entry := InputSnapshotEntry{
			Role:       ref.Role,
			Order:      ref.Order,
			Kind:       ref.Kind,
			NodeID:     ref.NodeID,
			ResourceID: ref.ResourceID,
			Resolution: ref.Resolution,
		}
		if ref.Kind == "text" && ref.Text != "" {
			entry.Text = ref.Text
		}
		entries = append(entries, entry)
	}

	normPrompt := strings.TrimSpace(prompt)
	normModel := strings.TrimSpace(nodeModelKey(meta))
	normParams := canonicalizeParameters(nodeParametersValue(meta))

	fpEntries := make([]any, 0, len(entries))
	for _, entry := range entries {
		ident := entry.ResourceID
		if ident == "" {
			ident = entry.NodeID
		}
		textVal := ""
		if entry.Kind == "text" {
			textVal = entry.Text
		}
		fpEntries = append(fpEntries, []any{entry.Role, entry.Order, entry.Kind, ident, entry.Resolution, textVal})
	}
	fingerprint := canonicalJSON([]any{fpEntries, normPrompt, normModel, normParams})

	return &InputSnapshot{
		Fingerprint: fingerprint,
		Entries:     entries,
		Prompt:      normPrompt,
		Model:       normModel,
		Parameters:  normParams,
	}
}

func nodePromptOf(node map[string]any) string {
	meta := mapOf(node["metadata"])
	for _, key := range []string{"panoramaSourcePrompt", "composerContent", "prompt"} {
		if value := rawString(meta[key]); value != "" {
			return value
		}
	}
	return ""
}

func nodeModelKey(meta map[string]any) string {
	if logical := rawString(meta["logicalModelId"]); logical != "" {
		return "logical:" + logical
	}
	return rawString(meta["model"]) + "@" + rawString(meta["channelId"])
}

// nodeParametersValue 严格对齐前端 node-dependencies.ts 的 19 项参数元组，保证跨端快照完全一致。
func nodeParametersValue(meta map[string]any) []any {
	var specOptions any
	if spec := mapOf(meta["generationSpec"]); spec != nil {
		if opts, ok := spec["options"]; ok && !isJSFalsy(opts) {
			specOptions = opts
		}
	}
	return []any{
		jsOrEmpty(meta["size"]),
		jsOrEmpty(meta["quality"]),
		jsOrEmpty(meta["imageResolution"]),
		jsNullishOrEmpty(meta["count"]),
		jsOrEmpty(meta["mode"]),
		jsOrEmpty(meta["generationMode"]),
		jsOrEmpty(meta["generationType"]),
		jsOrEmpty(meta["transparentBackground"]),
		jsOrEmpty(meta["imageParameters"]),
		jsOrEmpty(meta["seconds"]),
		jsOrEmpty(meta["vquality"]),
		jsOrEmpty(meta["generateAudio"]),
		jsOrEmpty(meta["watermark"]),
		jsOrEmpty(meta["audioVoice"]),
		jsOrEmpty(meta["audioFormat"]),
		jsOrEmpty(meta["audioSpeed"]),
		jsOrEmpty(meta["audioInstructions"]),
		jsOrEmpty(meta["audioMode"]),
		specOptions,
	}
}

func candidateFromNode(node map[string]any) (Candidate, bool) {
	nodeID := rawString(node["id"])
	nodeType := rawString(node["type"])
	meta := mapOf(node["metadata"])
	title := rawString(node["title"])
	if nodeType == "text" {
		text := strings.TrimSpace(rawString(meta["content"]))
		if text == "" {
			return Candidate{}, false
		}
		return Candidate{NodeID: nodeID, Kind: "text", Title: title, Text: text}, true
	}
	kind := ""
	switch nodeType {
	case "image", "panorama":
		kind = "image"
	case "video":
		kind = "video"
	case "audio":
		kind = "audio"
	case "character", "product":
		img, ok := anchorcard.PrimaryImage(node)
		if !ok {
			return Candidate{}, false
		}
		resourceKey := NormalizeMediaResourceKey(img.StorageKey)
		if resourceKey == "" {
			resourceKey = NormalizeMediaResourceKey(img.PreviewURL)
		}
		return Candidate{
			NodeID:     nodeID,
			Kind:       "image",
			ResourceID: resourceKey,
			StorageKey: img.StorageKey,
			URL:        img.PreviewURL,
			Title:      title,
		}, true
	default:
		return Candidate{}, false
	}
	content := strings.TrimSpace(rawString(meta["content"]))
	storageKey := strings.TrimSpace(rawString(meta["storageKey"]))
	if content == "" && storageKey == "" {
		return Candidate{}, false
	}
	resourceKey := ""
	for _, field := range []string{"storageKey", "resourceKey", "content", "url", "dataUrl"} {
		if key := NormalizeMediaResourceKey(rawString(meta[field])); key != "" {
			resourceKey = key
			break
		}
	}
	return Candidate{
		NodeID:     nodeID,
		Kind:       kind,
		ResourceID: resourceKey,
		StorageKey: storageKey,
		URL:        content,
		Title:      title,
	}, true
}

func specFromMetadata(meta map[string]any) *Spec {
	rawSpec := mapOf(meta["generationSpec"])
	if rawSpec == nil {
		return nil
	}
	rawBindings, ok := rawSpec["referenceBindings"].([]any)
	if !ok || len(rawBindings) == 0 {
		return nil
	}
	bindings := make([]Binding, 0, len(rawBindings))
	for _, item := range rawBindings {
		obj := mapOf(item)
		if obj == nil {
			continue
		}
		order, _ := intFromAny(obj["order"])
		bindings = append(bindings, Binding{
			ID:          rawString(obj["id"]),
			NodeID:      rawString(obj["nodeId"]),
			ResourceID:  rawString(obj["resourceId"]),
			TransientID: rawString(obj["transientId"]),
			MediaType:   rawString(obj["mediaType"]),
			Role:        rawString(obj["role"]),
			Order:       order,
			Resolution:  rawString(obj["resolution"]),
		})
	}
	if len(bindings) == 0 {
		return nil
	}
	version, _ := intFromAny(rawSpec["version"])
	return &Spec{
		Version:           version,
		Mode:              rawString(rawSpec["mode"]),
		Prompt:            rawString(rawSpec["prompt"]),
		Options:           rawSpec["options"],
		TextInputMode:     rawString(rawSpec["textInputMode"]),
		ReferenceBindings: bindings,
	}
}

func canonicalizeParameters(params []any) string {
	return canonicalJSON(normalizeNestedJSONStrings(params))
}

// normalizeNestedJSONStrings 与前端 input-dependencies.ts 保持一致：递归规范化嵌套在字符串中的 JSON 键序。
func normalizeNestedJSONStrings(value any) any {
	switch typed := value.(type) {
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = normalizeNestedJSONStrings(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = normalizeNestedJSONStrings(v)
		}
		return out
	case string:
		trimmed := strings.TrimSpace(typed)
		if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
			(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
			var parsed any
			if json.Unmarshal([]byte(trimmed), &parsed) == nil {
				return canonicalJSON(normalizeNestedJSONStrings(parsed))
			}
		}
		return typed
	default:
		return value
	}
}

// canonicalJSON 输出无 HTML 转义、键字典序排列的紧凑 JSON，与前端 json-canonicalize（RFC 8785）保持一致。
func canonicalJSON(value any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func isJSFalsy(value any) bool {
	if value == nil {
		return true
	}
	switch typed := value.(type) {
	case string:
		return typed == ""
	case bool:
		return !typed
	case int:
		return typed == 0
	case int64:
		return typed == 0
	case float64:
		return typed == 0
	case json.Number:
		f, err := typed.Float64()
		return err == nil && f == 0
	default:
		return false
	}
}

func jsOrEmpty(value any) any {
	if isJSFalsy(value) {
		return ""
	}
	return value
}

func jsNullishOrEmpty(value any) any {
	if value == nil {
		return ""
	}
	return value
}

func rawString(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func mapOf(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return nil
}

func intFromAny(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		return int(parsed), err == nil
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return 0, false
	}
}
