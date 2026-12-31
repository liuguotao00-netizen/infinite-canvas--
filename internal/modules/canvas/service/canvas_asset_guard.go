package service

import (
	"encoding/json"
	storageservice "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
	sharedassets "mfncanvas/internal/shared/assets"
	"slices"
	"sort"
	"strings"
)

const (
	CanvasAssetReferenceScopePrimary = "primary"
	CanvasAssetReferenceScopeHistory = "history"
	CanvasAssetReferenceScopePreview = "preview"
)

type CanvasMediaAssetReference struct {
	AssetID    string
	ResourceID string
	NodeID     string
	// RequiresAssetBinding 为 true 时表示该主媒体节点必须绑定活跃 user_assets 记录（如普通 image/video/audio/panorama）；
	// 角色卡造型图/音色、商品卡多角度图及本地预处理 media-conversion 产出图直接归属 resources，设为 false，仅校验本人 ready 资源并写入 resource_references。
	RequiresAssetBinding bool
}

// CanvasAssetReference 是画布文档中的一条素材/资源引用；Scope 区分主媒体、历史版本与预览/其他引用。
type CanvasAssetReference struct {
	AssetID    string `json:"assetId,omitempty"`
	ResourceID string `json:"resourceId,omitempty"`
	NodeID     string `json:"nodeId,omitempty"`
	Scope      string `json:"scope"`
}

func CanvasMediaAssetsPendingError() *kernel.AppError {
	return kernel.NewBusinessError(kernel.ReasonCanvasMediaAssetsPending, "画布媒体尚未进入素材库，正在重新对齐")
}

func CanvasResourcesMissingError(resourceIDs []string) *kernel.AppError {
	err := kernel.NewBusinessError(kernel.ReasonCanvasResourcesMissing, "画布引用的素材已变化，当前内容未被覆盖，请修复缺失素材后重试")
	if len(resourceIDs) > 0 {
		err.Details = map[string]any{"resourceIds": resourceIDs}
	}
	return err
}

// CanvasMediaAssetReferences 解析活动媒体节点的主媒体引用与全文档资源 ID。
// 它是画布保存校验与素材反向引用检查共用的唯一解析入口。
func CanvasMediaAssetReferences(raw json.RawMessage) ([]CanvasMediaAssetReference, []string, error) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, nil, err
	}
	refs, ids := CanvasMediaAssetReferencesFromDoc(payload)
	return refs, ids, nil
}

// CanvasMediaAssetReferencesFromDoc 直接从已解析的内存画布文档提取活动媒体节点引用与全文档资源 ID（零反序列化）。
// 全文档资源 ID 提取统一委托权威实现 shared/assets.ExtractResourceIDsFromAny，与落库 resource_references 规则完全一致。
func CanvasMediaAssetReferencesFromDoc(payload map[string]any) ([]CanvasMediaAssetReference, []string) {
	if payload == nil {
		return []CanvasMediaAssetReference{}, []string{}
	}
	references := make([]CanvasMediaAssetReference, 0)
	resourceIDs := map[string]struct{}{}
	for _, id := range sharedassets.ExtractResourceIDsFromAny(payload) {
		resourceIDs[id] = struct{}{}
	}
	visitNode := func(node map[string]any) {
		if node == nil {
			return
		}
		nodeID := canvasStringValue(node["id"])
		nodeType := canvasStringValue(node["type"])
		metadata, _ := node["metadata"].(map[string]any)
		if nodeType == "character" || nodeType == "product" {
			// 角色卡服装图、音色样本与商品卡多角度图独立归属锚点卡库，无需写入 user_assets，
			// 仅校验本人 ready 资源归属并纳入 resource_references 防 24h GC 误删。
			imgKeys, audioKeys := anchorcard.AllReferencedMediaResources(nodeType, metadata)
			for _, rawKey := range append(imgKeys, audioKeys...) {
				if resourceID := storageservice.ParseResourceID(rawKey); resourceID != "" {
					references = append(references, CanvasMediaAssetReference{
						ResourceID:           resourceID,
						NodeID:               nodeID,
						RequiresAssetBinding: false,
					})
					resourceIDs[resourceID] = struct{}{}
				}
			}
			return
		}
		if !isCanvasMediaKind(nodeType) {
			return
		}
		resourceID := firstCanvasResourceID(canvasStringValue(metadata["storageKey"]), canvasStringValue(metadata["content"]))
		if resourceID == "" {
			return
		}
		assetID := strings.TrimSpace(canvasStringValue(metadata["assetId"]))
		requiresBinding := strings.ToLower(strings.TrimSpace(nodeType)) != "media-conversion"
		references = append(references, CanvasMediaAssetReference{
			AssetID:              assetID,
			ResourceID:           resourceID,
			NodeID:               nodeID,
			RequiresAssetBinding: requiresBinding,
		})
		resourceIDs[resourceID] = struct{}{}
	}
	switch rawNodes := payload["nodes"].(type) {
	case []map[string]any:
		for _, node := range rawNodes {
			visitNode(node)
		}
	case []any:
		for _, item := range rawNodes {
			node, _ := item.(map[string]any)
			visitNode(node)
		}
	}
	ids := make([]string, 0, len(resourceIDs))
	for id := range resourceIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return references, ids
}

// CanvasAssetReferences 解析文档中的主媒体、历史版本与预览/其他引用。
// 主媒体引用与保存校验使用同一节点类型集合；历史（mediaVersions、imageRotation）与预览（会话/智能体等）分开归类。
func CanvasAssetReferences(raw json.RawMessage) ([]CanvasAssetReference, error) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	references := make([]CanvasAssetReference, 0)
	seen := map[string]bool{}
	add := func(ref CanvasAssetReference) {
		ref.AssetID = strings.TrimSpace(ref.AssetID)
		ref.ResourceID = strings.TrimSpace(ref.ResourceID)
		ref.NodeID = strings.TrimSpace(ref.NodeID)
		if ref.AssetID == "" && ref.ResourceID == "" {
			return
		}
		if ref.Scope == "" {
			ref.Scope = CanvasAssetReferenceScopePreview
		}
		key := ref.Scope + "|" + ref.NodeID + "|" + ref.AssetID + "|" + ref.ResourceID
		if seen[key] {
			return
		}
		seen[key] = true
		references = append(references, ref)
	}
	nodes, _ := payload["nodes"].([]any)
	for _, item := range nodes {
		node, _ := item.(map[string]any)
		if node == nil {
			continue
		}
		nodeID := canvasStringValue(node["id"])
		nodeType := canvasStringValue(node["type"])
		metadata, _ := node["metadata"].(map[string]any)
		if metadata == nil {
			metadata = map[string]any{}
		}
		if assetID := canvasStringValue(metadata["assetId"]); assetID != "" {
			add(CanvasAssetReference{AssetID: assetID, NodeID: nodeID, Scope: CanvasAssetReferenceScopePrimary})
		}
		if isCanvasMediaKind(nodeType) {
			if resourceID := firstCanvasResourceID(canvasStringValue(metadata["storageKey"]), canvasStringValue(metadata["content"])); resourceID != "" {
				add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: CanvasAssetReferenceScopePrimary})
			}
			// 涂鸦草图节点的云端矢量场景文件（drawingStorageKey）同样属于主内容引用，防止被素材清理误回收。
			if drawingResourceID := firstCanvasResourceID(canvasStringValue(metadata["drawingStorageKey"])); drawingResourceID != "" {
				add(CanvasAssetReference{ResourceID: drawingResourceID, NodeID: nodeID, Scope: CanvasAssetReferenceScopePrimary})
			}
		} else if nodeType == "character" || nodeType == "product" {
			// 角色卡/商品卡嵌套的所有服装定妆照、音色样本与多角度商品图均升格为 Primary 主媒体引用，阻断素材库误删在用资源。
			imgKeys, audioKeys := anchorcard.AllReferencedMediaResources(nodeType, metadata)
			for _, rawKey := range append(imgKeys, audioKeys...) {
				if resourceID := storageservice.ParseResourceID(rawKey); resourceID != "" {
					add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: CanvasAssetReferenceScopePrimary})
				}
			}
		} else {
			// 非媒体节点（如文本节点）正文内嵌的 /api/resources/<id> 与 resource:<id> 属于画布主内容引用，
			// 必须纳入反向素材守卫，防止删除素材时漏检文本节点引用。
			for _, resourceID := range sharedassets.ExtractResourceIDsFromAny(metadata["content"]) {
				add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: CanvasAssetReferenceScopePrimary})
			}
			for _, resourceID := range sharedassets.ExtractResourceIDsFromAny(metadata["storageKey"]) {
				add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: CanvasAssetReferenceScopePrimary})
			}
		}
		if versions, ok := metadata["mediaVersions"].([]any); ok {
			for _, rawVersion := range versions {
				version, _ := rawVersion.(map[string]any)
				if version == nil {
					continue
				}
				if media, _ := version["media"].(map[string]any); media != nil {
					collectCanvasMediaObjectReferences(media, nodeID, CanvasAssetReferenceScopeHistory, add)
				}
				if candidates, ok := version["candidates"].([]any); ok {
					for _, rawCandidate := range candidates {
						candidate, _ := rawCandidate.(map[string]any)
						if candidate == nil {
							continue
						}
						if media, _ := candidate["media"].(map[string]any); media != nil {
							collectCanvasMediaObjectReferences(media, nodeID, CanvasAssetReferenceScopeHistory, add)
						}
						collectCanvasMediaObjectReferences(candidate, nodeID, CanvasAssetReferenceScopeHistory, add)
					}
				}
			}
		}
		if rotation, ok := metadata["imageRotation"].(map[string]any); ok {
			if original, ok := rotation["original"].(map[string]any); ok {
				if resourceID := firstCanvasResourceID(canvasStringValue(original["storageKey"]), canvasStringValue(original["content"])); resourceID != "" {
					add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: CanvasAssetReferenceScopeHistory})
				}
			}
			if variants, ok := rotation["variants"].(map[string]any); ok {
				for _, rawVariant := range variants {
					variant, _ := rawVariant.(map[string]any)
					if variant == nil {
						continue
					}
					if resourceID := firstCanvasResourceID(canvasStringValue(variant["storageKey"]), canvasStringValue(variant["content"])); resourceID != "" {
						add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: CanvasAssetReferenceScopeHistory})
					}
				}
			}
		}
		for key, value := range metadata {
			switch key {
			case "assetId", "storageKey", "content", "mediaVersions", "imageRotation", "characterCard", "productCard":
				continue
			}
			collectCanvasPreviewReferences(value, nodeID, add)
		}
	}
	for key, value := range payload {
		if key == "nodes" {
			continue
		}
		collectCanvasPreviewReferences(value, "", add)
	}
	return references, nil
}

// CanvasMediaVersionAssetReferences 解析 canvas_media_versions 表中的版本记录（主图、候选、生成/输入快照与回执），
// 提取其中所有素材 ID 与资源 ID 并统一归类为历史引用（history）；任一非空字段 JSON 损坏必须返回错误以 fail-closed。
func CanvasMediaVersionAssetReferences(nodeID, mediaJSON, candidatesJSON, generationJSON, inputSnapshotJSON, receiptJSON string) ([]CanvasAssetReference, error) {
	references := make([]CanvasAssetReference, 0)
	seen := map[string]bool{}
	add := func(ref CanvasAssetReference) {
		ref.AssetID = strings.TrimSpace(ref.AssetID)
		ref.ResourceID = strings.TrimSpace(ref.ResourceID)
		ref.NodeID = strings.TrimSpace(ref.NodeID)
		if ref.AssetID == "" && ref.ResourceID == "" {
			return
		}
		ref.Scope = CanvasAssetReferenceScopeHistory
		key := ref.Scope + "|" + ref.NodeID + "|" + ref.AssetID + "|" + ref.ResourceID
		if seen[key] {
			return
		}
		seen[key] = true
		references = append(references, ref)
	}
	if trimmed := strings.TrimSpace(mediaJSON); trimmed != "" {
		var media map[string]any
		if err := json.Unmarshal([]byte(trimmed), &media); err != nil {
			return nil, err
		}
		collectCanvasMediaObjectReferences(media, nodeID, CanvasAssetReferenceScopeHistory, add)
		collectCanvasStructuredReferences(media, nodeID, CanvasAssetReferenceScopeHistory, add)
	}
	if trimmed := strings.TrimSpace(candidatesJSON); trimmed != "" {
		var candidates []any
		if err := json.Unmarshal([]byte(trimmed), &candidates); err != nil {
			return nil, err
		}
		for _, rawCandidate := range candidates {
			candidate, _ := rawCandidate.(map[string]any)
			if candidate == nil {
				continue
			}
			if media, _ := candidate["media"].(map[string]any); media != nil {
				collectCanvasMediaObjectReferences(media, nodeID, CanvasAssetReferenceScopeHistory, add)
			}
			collectCanvasMediaObjectReferences(candidate, nodeID, CanvasAssetReferenceScopeHistory, add)
			collectCanvasStructuredReferences(candidate, nodeID, CanvasAssetReferenceScopeHistory, add)
		}
	}
	for _, rawField := range []string{generationJSON, inputSnapshotJSON, receiptJSON} {
		trimmed := strings.TrimSpace(rawField)
		if trimmed == "" {
			continue
		}
		var value any
		if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
			return nil, err
		}
		collectCanvasStructuredReferences(value, nodeID, CanvasAssetReferenceScopeHistory, add)
	}
	return references, nil
}

func collectCanvasMediaObjectReferences(media map[string]any, nodeID, scope string, add func(CanvasAssetReference)) {
	if media == nil {
		return
	}
	if assetID := canvasStringValue(media["assetId"]); assetID != "" {
		add(CanvasAssetReference{AssetID: assetID, NodeID: nodeID, Scope: scope})
	}
	for _, key := range []string{"storageKey", "content", "previewContent"} {
		if resourceID := storageservice.ParseResourceID(canvasStringValue(media[key])); resourceID != "" {
			add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: scope})
		}
	}
}

func collectCanvasPreviewReferences(value any, nodeID string, add func(CanvasAssetReference)) {
	collectCanvasStructuredReferences(value, nodeID, CanvasAssetReferenceScopePreview, add)
}

func collectCanvasStructuredReferences(value any, nodeID, scope string, add func(CanvasAssetReference)) {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if key == "assetId" {
				if assetID := canvasStringValue(child); assetID != "" {
					add(CanvasAssetReference{AssetID: assetID, NodeID: nodeID, Scope: scope})
				}
				continue
			}
			lowerKey := strings.ToLower(strings.TrimSpace(key))
			if lowerKey == "resourceid" || lowerKey == "resource_id" || lowerKey == "resourcekey" || lowerKey == "resource_key" {
				if text, ok := child.(string); ok {
					if resourceID := storageservice.ValidResourceID(text); resourceID != "" {
						add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: scope})
						continue
					}
				}
			}
			if canvasReferenceKey(lowerKey) {
				if text, ok := child.(string); ok {
					ids := sharedassets.ExtractResourceIDsFromAny(text)
					if len(ids) > 0 {
						for _, resourceID := range ids {
							add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: scope})
						}
						continue
					}
				}
			}
			collectCanvasStructuredReferences(child, nodeID, scope, add)
		}
	case []any:
		for _, child := range item {
			collectCanvasStructuredReferences(child, nodeID, scope, add)
		}
	case string:
		for _, resourceID := range sharedassets.ExtractResourceIDsFromAny(item) {
			add(CanvasAssetReference{ResourceID: resourceID, NodeID: nodeID, Scope: scope})
		}
	}
}

func canvasReferenceKey(lowerKey string) bool {
	switch lowerKey {
	case "storagekey", "resourcekey", "url", "dataurl", "content", "sourceurl", "coverurl", "sourceresultstoragekey":
		return true
	default:
		return strings.HasSuffix(lowerKey, "storagekey") || strings.HasSuffix(lowerKey, "resourcekey")
	}
}

func DocumentContainsResource(payload, resourceID string) bool {
	if strings.TrimSpace(resourceID) == "" {
		return false
	}
	return slices.Contains(sharedassets.ExtractResourceIDsFromTexts(payload), resourceID)
}

func firstCanvasResourceID(values ...string) string {
	for _, value := range values {
		if resourceID := storageservice.ParseResourceID(value); resourceID != "" {
			return resourceID
		}
	}
	return ""
}

func canvasStringValue(value any) string {
	text, _ := value.(string)
	return text
}

func isCanvasMediaKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image", "video", "audio", "panorama", "media-conversion":
		return true
	default:
		return false
	}
}
