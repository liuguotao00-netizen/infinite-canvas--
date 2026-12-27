package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	storageservice "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
)

const (
	CanvasMediaVersionSourceGenerate = "generate"
	CanvasMediaVersionSourceUpload   = "upload"
	CanvasMediaVersionMaxPageSize    = 100
	// CanvasMediaVersionMaxPerNode 是单节点历史版本数量硬上限；本地 30 条只是展示投影上限。
	CanvasMediaVersionMaxPerNode = 2000
)

// CanvasMediaVersionCreateRequest 是登记画布媒体版本的请求；身份与版本号由服务端校验分配。
type CanvasMediaVersionCreateRequest struct {
	ID              string          `json:"id,omitempty"`
	NodeID          string          `json:"nodeId"`
	ParentVersionID string          `json:"parentVersionId,omitempty"`
	Source          string          `json:"source"`
	Media           json.RawMessage `json:"media"`
	Candidates      json.RawMessage `json:"candidates,omitempty"`
	Generation      json.RawMessage `json:"generation,omitempty"`
	InputSnapshot   json.RawMessage `json:"inputSnapshot,omitempty"`
	Receipt         json.RawMessage `json:"receipt,omitempty"`
	DedupKey        string          `json:"dedupKey,omitempty"`
}

// CanvasMediaVersionRecord 是版本公开投影，字段与前端 CanvasMediaVersion 对齐。
type CanvasMediaVersionRecord struct {
	ID              string          `json:"id"`
	NodeID          string          `json:"nodeId"`
	Number          int             `json:"number"`
	ParentVersionID string          `json:"parentVersionId,omitempty"`
	Source          string          `json:"source"`
	CreatedAt       string          `json:"createdAt"`
	Media           json.RawMessage `json:"media"`
	Candidates      json.RawMessage `json:"candidates,omitempty"`
	Generation      json.RawMessage `json:"generation,omitempty"`
	InputSnapshot   json.RawMessage `json:"inputSnapshot,omitempty"`
	Receipt         json.RawMessage `json:"receipt,omitempty"`
}

// CanvasMediaVersionPage 是版本分页查询结果（按版本号倒序，支持加载更多历史）。
type CanvasMediaVersionPage struct {
	Items    []CanvasMediaVersionRecord `json:"items"`
	Total    int64                      `json:"total"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"pageSize"`
	HasMore  bool                       `json:"hasMore"`
}

// NormalizeCanvasMediaVersionCreateRequest 规范化并校验版本登记载荷；开发期硬切新合同，不接受旧字段兼容。
func NormalizeCanvasMediaVersionCreateRequest(req *CanvasMediaVersionCreateRequest) error {
	if req == nil {
		return kernel.BadRequest("缺少画布版本请求")
	}
	req.ID = strings.TrimSpace(req.ID)
	req.NodeID = strings.TrimSpace(req.NodeID)
	req.ParentVersionID = strings.TrimSpace(req.ParentVersionID)
	req.Source = strings.TrimSpace(req.Source)
	req.DedupKey = strings.TrimSpace(req.DedupKey)
	if req.NodeID == "" || len(req.NodeID) > 160 {
		return kernel.BadRequest("画布版本缺少有效节点 ID")
	}
	if len(req.ID) > 80 {
		return kernel.BadRequest("画布版本 ID 过长")
	}
	if len(req.ParentVersionID) > 80 {
		return kernel.BadRequest("父版本 ID 过长")
	}
	if req.Source != CanvasMediaVersionSourceGenerate && req.Source != CanvasMediaVersionSourceUpload {
		return kernel.BadRequest("画布版本来源无效")
	}
	var media map[string]any
	if len(req.Media) == 0 || json.Unmarshal(req.Media, &media) != nil || media == nil {
		return kernel.BadRequest("画布版本缺少有效媒体")
	}
	if jsonStringValue(media["storageKey"]) == "" && jsonStringValue(media["content"]) == "" {
		return kernel.BadRequest("画布版本媒体缺少原件身份")
	}
	for _, field := range []struct {
		name string
		raw  *json.RawMessage
	}{
		{"生成配置", &req.Generation}, {"输入快照", &req.InputSnapshot}, {"执行回执", &req.Receipt},
	} {
		if len(*field.raw) == 0 {
			continue
		}
		var value map[string]any
		if json.Unmarshal(*field.raw, &value) != nil || value == nil {
			return kernel.BadRequest("画布版本" + field.name + "必须是有效 JSON 对象")
		}
	}
	if len(req.Candidates) > 0 {
		mediaList, err := CanvasMediaVersionCandidateMedia(req.Candidates)
		if err != nil {
			return err
		}
		if len(mediaList) > 32 {
			return kernel.BadRequest("画布版本候选数量超过上限")
		}
		for _, candidateMedia := range mediaList {
			var mediaValue map[string]any
			if json.Unmarshal(candidateMedia, &mediaValue) != nil || mediaValue == nil {
				return kernel.BadRequest("画布版本候选媒体必须是有效 JSON 对象")
			}
			if jsonStringValue(mediaValue["storageKey"]) == "" && jsonStringValue(mediaValue["content"]) == "" {
				return kernel.BadRequest("画布版本候选媒体缺少原件身份")
			}
		}
	}
	if req.ParentVersionID != "" && req.ID != "" && req.ParentVersionID == req.ID {
		return kernel.BadRequest("画布版本不能引用自身作为父版本")
	}
	if req.DedupKey == "" {
		if req.ID != "" {
			req.DedupKey = "id:" + req.ID
		} else {
			req.DedupKey = "media:" + CanvasMediaVersionFingerprint(req.Media, req.Source)
		}
	}
	if len(req.DedupKey) > 190 {
		return kernel.BadRequest("画布版本幂等键过长")
	}
	return nil
}

func jsonStringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

// CanvasMediaVersionFingerprint 计算版本媒体内容指纹（忽略临时 URL，优先稳定 storageKey）。
func CanvasMediaVersionFingerprint(media json.RawMessage, source string) string {
	var value map[string]any
	identity := ""
	if json.Unmarshal(media, &value) == nil {
		if storageKey := jsonStringValue(value["storageKey"]); storageKey != "" {
			identity = storageKey
		} else if content := jsonStringValue(value["content"]); content != "" && !strings.HasPrefix(content, "data:") {
			identity = content
		} else {
			identity = jsonStringValue(value["assetId"])
		}
	}
	if identity == "" {
		var compact bytes.Buffer
		if err := json.Compact(&compact, media); err == nil {
			identity = compact.String()
		} else {
			identity = string(media)
		}
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(source) + "|" + identity))
	return hex.EncodeToString(sum[:])
}

// CanvasMediaVersionResourceIDs 从媒体快照中提取资源身份（只读解析，不修改媒体）。
func CanvasMediaVersionResourceIDs(media json.RawMessage) []string {
	var value map[string]any
	if json.Unmarshal(media, &value) != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, key := range []string{"storageKey", "content", "previewContent"} {
		text := jsonStringValue(value[key])
		if text == "" {
			continue
		}
		if resourceID := storageservice.ParseResourceID(text); resourceID != "" && !seen[resourceID] {
			seen[resourceID] = true
			out = append(out, resourceID)
		}
	}
	return out
}

// CanvasMediaVersionMediaAssetIDs 提取版本媒体上的素材 ID（可选校验，属于该账号有效素材）。
func CanvasMediaVersionMediaAssetIDs(media json.RawMessage) []string {
	var value map[string]any
	if json.Unmarshal(media, &value) != nil {
		return nil
	}
	assetID := jsonStringValue(value["assetId"])
	if assetID == "" {
		return nil
	}
	return []string{assetID}
}

// CanvasProjectNodeExists 判断画布投影文档中是否存在指定节点（版本只能挂到可见节点上）。
func CanvasProjectNodeExists(projectData, nodeID string) bool {
	var payload struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if json.Unmarshal([]byte(projectData), &payload) != nil {
		return false
	}
	nodeID = strings.TrimSpace(nodeID)
	for _, node := range payload.Nodes {
		if jsonStringValue(node["id"]) == nodeID {
			return true
		}
	}
	return false
}

// CanvasProjectCurrentMediaVersion 返回文档中节点当前选中的版本 ID；不存在返回空串。
func CanvasProjectCurrentMediaVersion(projectData, nodeID string) string {
	var payload struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if json.Unmarshal([]byte(projectData), &payload) != nil {
		return ""
	}
	nodeID = strings.TrimSpace(nodeID)
	for _, node := range payload.Nodes {
		if jsonStringValue(node["id"]) != nodeID {
			continue
		}
		metadata, _ := node["metadata"].(map[string]any)
		return jsonStringValue(metadata["currentMediaVersionId"])
	}
	return ""
}

// CanvasMediaVersionDetectCycle 沿父链检测新版本是否会形成环；已存在版本数量有界（单节点最多上限保护）。
func CanvasMediaVersionDetectCycle(versionID string, parentChain []string) error {
	versionID = strings.TrimSpace(versionID)
	if versionID == "" {
		return nil
	}
	if len(parentChain) > 512 {
		return kernel.NewBusinessError(kernel.ReasonConflict, "版本父链过长，拒绝登记")
	}
	for _, id := range parentChain {
		if strings.TrimSpace(id) == versionID {
			return kernel.NewBusinessError(kernel.ReasonConflict, "版本父版本形成环路，拒绝登记")
		}
	}
	return nil
}

// CanvasMediaVersionListQuery 已规范化分页参数。
type CanvasMediaVersionListQuery struct {
	NodeID   string
	Page     int
	PageSize int
}

func NormalizeCanvasMediaVersionListQuery(nodeID string, page, pageSize int) CanvasMediaVersionListQuery {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > CanvasMediaVersionMaxPageSize {
		pageSize = CanvasMediaVersionMaxPageSize
	}
	return CanvasMediaVersionListQuery{NodeID: strings.TrimSpace(nodeID), Page: page, PageSize: pageSize}
}

// CanvasMediaVersionCandidateMedia 解析持久候选数组并返回各候选媒体原始 JSON；格式非法时拒绝。
func CanvasMediaVersionCandidateMedia(raw json.RawMessage) ([]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var items []struct {
		OutputIndex int             `json:"outputIndex"`
		Label       string          `json:"label,omitempty"`
		Media       json.RawMessage `json:"media"`
	}
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return nil, kernel.BadRequest("画布版本候选必须是有效数组")
	}
	if len(items) == 0 {
		return nil, kernel.BadRequest("画布版本候选数组不能为空")
	}
	seen := map[int]bool{}
	out := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		if item.OutputIndex < 0 || item.OutputIndex >= 64 || seen[item.OutputIndex] {
			return nil, kernel.BadRequest("画布版本候选输出序号无效或重复")
		}
		seen[item.OutputIndex] = true
		if len(item.Media) == 0 {
			return nil, kernel.BadRequest("画布版本候选缺少媒体")
		}
		out = append(out, item.Media)
	}
	return out, nil
}

func CanvasMediaVersionConflict(message string) error {
	return document.NewConflictError(kernel.ReasonCanvasFieldConflict, message)
}

// CanvasMediaVersionRequestDigest 计算同去重键重放的请求内容摘要：
// 覆盖节点、父版本、来源与全部媒体/候选/配置快照；同键异摘要必须返回幂等冲突而不是静默返回旧版本。
// 客户端版本 ID 不参与摘要：未传 ID 时由服务端生成，重放同键同参仍须命中同一记录。
func CanvasMediaVersionRequestDigest(req CanvasMediaVersionCreateRequest) string {
	return canvasMediaVersionDigest(
		req.NodeID, req.ParentVersionID, req.Source,
		canonicalCanvasVersionJSON(req.Media), canonicalCanvasVersionJSON(req.Candidates),
		canonicalCanvasVersionJSON(req.Generation), canonicalCanvasVersionJSON(req.InputSnapshot),
		canonicalCanvasVersionJSON(req.Receipt),
	)
}

// CanvasMediaVersionStoredDigest 按持久化版本记录重算同一请求摘要，用于去重重放与同键异参校验。
func CanvasMediaVersionStoredDigest(nodeID, parentVersionID, source, mediaJSON, candidatesJSON, generationJSON, inputSnapshotJSON, receiptJSON string) string {
	return canvasMediaVersionDigest(nodeID, parentVersionID, source,
		canonicalCanvasVersionJSON(json.RawMessage(mediaJSON)), canonicalCanvasVersionJSON(json.RawMessage(candidatesJSON)),
		canonicalCanvasVersionJSON(json.RawMessage(generationJSON)), canonicalCanvasVersionJSON(json.RawMessage(inputSnapshotJSON)),
		canonicalCanvasVersionJSON(json.RawMessage(receiptJSON)))
}

func canvasMediaVersionDigest(nodeID, parentVersionID, source string, fields ...string) string {
	parts := []string{strings.TrimSpace(nodeID), strings.TrimSpace(parentVersionID), strings.TrimSpace(source)}
	parts = append(parts, fields...)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func canonicalCanvasVersionJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return compactCanvasVersionJSON(raw)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return compactCanvasVersionJSON(raw)
	}
	return string(encoded)
}

func compactCanvasVersionJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return string(raw)
	}
	return compact.String()
}

func CanvasMediaVersionTimeString(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}
