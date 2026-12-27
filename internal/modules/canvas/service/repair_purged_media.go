package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	storageservice "mfncanvas/internal/modules/storage/service"

	"gorm.io/gorm"
)

type canvasResourceReferencePath struct {
	path string
	id   string
}

type canvasMediaAssetBindingKey struct {
	nodeID     string
	resourceID string
	assetID    string
}

// ActiveAssetsLoader 在事务内按素材 ID 集合加载当前用户未归档的活跃素材 payload。
type ActiveAssetsLoader func(tx *gorm.DB, userID string, ids []string) (map[string]string, error)

// RepairPurgedCanvasMediaOnSave 在保存/同步已有画布前温和剥离已不存在于 resources 表的历史断链引用，
// 并在原 assetId 已删除但底层 resource 仍属本人 ready 状态时自动重绑至同用户另一关联素材（或清除陈旧 assetId）。
// 安全边界（对齐影策）：仅允许修复在服务端已持久化旧文档（before）相同路径上原本就存在的失效引用；
// 本次写入新引入或移动路径的无效/跨用户资源引用绝不静默剥离或重绑，仍由 validateMediaTx 严格拒绝。
func RepairPurgedCanvasMediaOnSave(tx *gorm.DB, ownerKey string, before, candidate json.RawMessage, activeAssets ...ActiveAssetsLoader) (json.RawMessage, error) {
	if tx == nil || len(before) == 0 || len(candidate) == 0 {
		return candidate, nil
	}
	previous, err := collectDocumentResourceReferencePaths(before)
	if err != nil {
		return nil, fmt.Errorf("读取已保存画布资源引用失败: %w", err)
	}
	if len(previous) == 0 {
		return candidate, nil
	}
	oldReferences := make(map[canvasResourceReferencePath]struct{}, len(previous))
	oldResourceIDs := make(map[string]struct{}, len(previous))
	for _, ref := range previous {
		oldReferences[ref] = struct{}{}
		oldResourceIDs[ref.id] = struct{}{}
	}
	current, err := collectDocumentResourceReferencePaths(candidate)
	if err != nil {
		return nil, fmt.Errorf("读取待保存画布资源引用失败: %w", err)
	}
	allIDs := make(map[string]struct{}, len(oldResourceIDs)+len(current))
	for id := range oldResourceIDs {
		allIDs[id] = struct{}{}
	}
	for _, ref := range current {
		allIDs[ref.id] = struct{}{}
	}
	ready, err := storageservice.ReadyResourceIDs(tx, ownerKey, sortedStringSet(allIDs))
	if err != nil {
		return nil, err
	}
	stale := make(map[canvasResourceReferencePath]struct{})
	for _, ref := range current {
		if _, existed := oldReferences[ref]; !existed {
			continue
		}
		if _, ok := ready[ref.id]; !ok {
			stale[ref] = struct{}{}
		}
	}
	var document any
	if len(stale) > 0 {
		if err := json.Unmarshal(candidate, &document); err != nil {
			return nil, err
		}
		var previousDocument any
		if err := json.Unmarshal(before, &previousDocument); err != nil {
			return nil, err
		}
		document = sanitizePurgedCanvasValue(document, "", "", stale)
		resetPurgedCanvasNodeTaskBindings(document, previousDocument, stale, ready)
	}
	var loader ActiveAssetsLoader
	if len(activeAssets) > 0 {
		loader = activeAssets[0]
	}
	if loader != nil {
		if document == nil {
			if err := json.Unmarshal(candidate, &document); err != nil {
				return nil, err
			}
		}
		rebound, err := rebindDeletedCanvasAssets(tx, ownerKey, before, document, ready, loader)
		if err != nil {
			return nil, err
		}
		if len(stale) == 0 && !rebound {
			return candidate, nil
		}
		return json.Marshal(document)
	}
	if len(stale) == 0 {
		return candidate, nil
	}
	return json.Marshal(document)
}

// rebindDeletedCanvasAssets 对齐影策：当画布节点已持久化的 assetId 已被删除（或不再指向该资源），
// 但底层 resource 仍属本人 ready 状态时，优先自动重绑到同一用户的另一关联活跃素材；
// 若已无其他活跃素材行引用该资源，则清除陈旧 metadata.assetId 并保留有效 resource，解除 409 锁死。
func rebindDeletedCanvasAssets(
	tx *gorm.DB,
	ownerKey string,
	before json.RawMessage,
	document any,
	ready map[string]struct{},
	loadActiveAssets ActiveAssetsLoader,
) (bool, error) {
	if loadActiveAssets == nil {
		return false, nil
	}
	previous, _, err := CanvasMediaAssetReferences(before)
	if err != nil {
		return false, err
	}
	if len(previous) == 0 {
		return false, nil
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return false, err
	}
	current, _, err := CanvasMediaAssetReferences(encoded)
	if err != nil {
		return false, err
	}
	oldBindings := make(map[canvasMediaAssetBindingKey]struct{}, len(previous))
	for _, ref := range previous {
		if ref.AssetID == "" {
			continue
		}
		oldBindings[canvasMediaAssetBindingKey{nodeID: ref.NodeID, resourceID: ref.ResourceID, assetID: ref.AssetID}] = struct{}{}
	}
	if len(oldBindings) == 0 {
		return false, nil
	}
	assetIDSet := make(map[string]struct{})
	for _, ref := range current {
		if ref.AssetID == "" {
			continue
		}
		key := canvasMediaAssetBindingKey{nodeID: ref.NodeID, resourceID: ref.ResourceID, assetID: ref.AssetID}
		if _, persisted := oldBindings[key]; persisted {
			assetIDSet[ref.AssetID] = struct{}{}
		}
	}
	if len(assetIDSet) == 0 {
		return false, nil
	}
	ownedAssets, err := loadActiveAssets(tx, ownerKey, sortedStringSet(assetIDSet))
	if err != nil {
		return false, err
	}
	missing := make([]CanvasMediaAssetReference, 0)
	missingResourceSet := make(map[string]struct{})
	for _, ref := range current {
		if ref.AssetID == "" {
			continue
		}
		key := canvasMediaAssetBindingKey{nodeID: ref.NodeID, resourceID: ref.ResourceID, assetID: ref.AssetID}
		if _, persisted := oldBindings[key]; !persisted {
			continue
		}
		if payload, exists := ownedAssets[ref.AssetID]; exists && DocumentContainsResource(payload, ref.ResourceID) {
			continue
		}
		if _, ok := ready[ref.ResourceID]; ok {
			missing = append(missing, ref)
			missingResourceSet[ref.ResourceID] = struct{}{}
		}
	}
	if len(missing) == 0 {
		return false, nil
	}
	candidateIDsByRes, err := storageservice.ListAssetIDsByResourcesTx(tx, ownerKey, sortedStringSet(missingResourceSet))
	if err != nil {
		return false, err
	}
	allCandidateIDs := make(map[string]struct{})
	for _, ref := range missing {
		for _, candID := range candidateIDsByRes[ref.ResourceID] {
			if candID != "" && candID != ref.AssetID {
				allCandidateIDs[candID] = struct{}{}
			}
		}
	}
	var candidatePayloads map[string]string
	if len(allCandidateIDs) > 0 {
		candidatePayloads, err = loadActiveAssets(tx, ownerKey, sortedStringSet(allCandidateIDs))
		if err != nil {
			return false, err
		}
	}
	changed := false
	for _, ref := range missing {
		replacement := ""
		for _, candID := range candidateIDsByRes[ref.ResourceID] {
			if candID == "" || candID == ref.AssetID {
				continue
			}
			if payload, ok := candidatePayloads[candID]; ok && DocumentContainsResource(payload, ref.ResourceID) {
				replacement = candID
				break
			}
		}
		if setOrClearCanvasNodeAssetID(document, ref.NodeID, replacement) {
			changed = true
		}
	}
	return changed, nil
}

func setOrClearCanvasNodeAssetID(document any, nodeID, assetID string) bool {
	if nodeID == "" {
		return false
	}
	root, ok := document.(map[string]any)
	if !ok {
		return false
	}
	nodes, _ := root["nodes"].([]any)
	for _, value := range nodes {
		node, _ := value.(map[string]any)
		if node == nil || canvasStringValue(node["id"]) != nodeID {
			continue
		}
		metadata, _ := node["metadata"].(map[string]any)
		if metadata == nil {
			return false
		}
		if assetID == "" {
			if _, exists := metadata["assetId"]; !exists {
				return false
			}
			delete(metadata, "assetId")
			return true
		}
		metadata["assetId"] = assetID
		return true
	}
	return false
}

func collectDocumentResourceReferencePaths(raw json.RawMessage) ([]canvasResourceReferencePath, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	refs := make([]canvasResourceReferencePath, 0)
	walkDocumentResourceReferencePaths(value, "", "", &refs)
	return refs, nil
}

func walkDocumentResourceReferencePaths(value any, parentKey, path string, into *[]canvasResourceReferencePath) {
	switch item := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(item))
		for key := range item {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			child := item[key]
			childPath := joinCanvasReferencePath(path, key)
			if text, ok := child.(string); ok {
				if id := canvasPurgedResourceIDForField(key, text); id != "" {
					*into = append(*into, canvasResourceReferencePath{path: childPath, id: id})
					continue
				}
			}
			walkDocumentResourceReferencePaths(child, key, childPath, into)
		}
	case []any:
		for index, child := range item {
			childPath := canvasReferenceArrayPath(path, index, child)
			if text, ok := child.(string); ok {
				if id := canvasPurgedResourceIDForField(parentKey, text); id != "" {
					*into = append(*into, canvasResourceReferencePath{path: childPath, id: id})
					continue
				}
			}
			walkDocumentResourceReferencePaths(child, parentKey, childPath, into)
		}
	}
}

func sanitizePurgedCanvasValue(value any, parentKey, path string, stale map[canvasResourceReferencePath]struct{}) any {
	switch item := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(item))
		keys := make([]string, 0, len(item))
		for key := range item {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			child := item[key]
			childPath := joinCanvasReferencePath(path, key)
			if (key == "videoPreview" || key == "imageRotation") && canvasValueHasPurgedReference(child, childPath, stale) {
				continue
			}
			if text, ok := child.(string); ok {
				if id := canvasPurgedResourceIDForField(key, text); id != "" {
					if _, remove := stale[canvasResourceReferencePath{path: childPath, id: id}]; remove {
						continue
					}
				}
			}
			sanitized := sanitizePurgedCanvasValue(child, key, childPath, stale)
			if key == "mediaVersions" {
				if versions, ok := sanitized.([]any); ok && len(versions) == 0 {
					continue
				}
			}
			result[key] = sanitized
		}
		return result
	case []any:
		result := make([]any, 0, len(item))
		for index, child := range item {
			childPath := canvasReferenceArrayPath(path, index, child)
			if parentKey == "mediaVersions" && canvasValueHasPurgedReference(child, childPath, stale) {
				continue
			}
			if text, ok := child.(string); ok {
				if id := canvasPurgedResourceIDForField(parentKey, text); id != "" {
					if _, remove := stale[canvasResourceReferencePath{path: childPath, id: id}]; remove {
						continue
					}
				}
			}
			result = append(result, sanitizePurgedCanvasValue(child, parentKey, childPath, stale))
		}
		return result
	default:
		return value
	}
}

func resetPurgedCanvasNodeTaskBindings(document, previousDocument any, stale map[canvasResourceReferencePath]struct{}, ready map[string]struct{}) {
	root, ok := document.(map[string]any)
	if !ok {
		return
	}
	previousRoot, _ := previousDocument.(map[string]any)
	previousNodes, _ := previousRoot["nodes"].([]any)
	previousMetadata := make(map[string]map[string]any, len(previousNodes))
	for _, value := range previousNodes {
		node, _ := value.(map[string]any)
		id, _ := node["id"].(string)
		metadata, _ := node["metadata"].(map[string]any)
		if id != "" && metadata != nil {
			previousMetadata[id] = metadata
		}
	}
	nodes, ok := root["nodes"].([]any)
	if !ok {
		return
	}
	for _, value := range nodes {
		node, ok := value.(map[string]any)
		if !ok {
			continue
		}
		metadata, ok := node["metadata"].(map[string]any)
		if !ok {
			continue
		}
		nodeID, _ := node["id"].(string)
		mainMediaPurged := false
		for _, field := range []string{"storageKey", "content"} {
			path := "nodes[" + nodeID + "].metadata." + field
			for ref := range stale {
				if ref.path == path {
					mainMediaPurged = true
					break
				}
			}
		}
		if !mainMediaPurged {
			continue
		}
		old := previousMetadata[nodeID]
		replacementMediaPresent := false
		for _, field := range []string{"storageKey", "content"} {
			text, exists := metadata[field].(string)
			if !exists || strings.TrimSpace(text) == "" {
				continue
			}
			if id := storageservice.ParseResourceID(text); id != "" {
				if _, ok := ready[id]; ok {
					replacementMediaPresent = true
				}
			} else if old == nil || text != old[field] {
				replacementMediaPresent = true
			}
		}
		if replacementMediaPresent {
			continue
		}
		for _, field := range []string{"content", "previewContent"} {
			if current, exists := metadata[field]; exists && (old == nil || current == old[field]) {
				delete(metadata, field)
			}
		}
		delete(metadata, "assetId")
		delete(metadata, "agentGenerationContinuation")
		metadata["status"] = "idle"
		for _, field := range []string{
			"taskId", "taskClientOperationId", "retryOf", "attemptGroupId", "taskStatus", "taskProgress",
			"taskStage", "taskMediaStage", "taskCanRecoverMedia", "taskProvider", "taskStartedAt",
			"taskCompletedAt", "taskDurationMs", "taskErrorCode", "taskOfficialStatus", "taskReceiptRecorded",
			"taskCreatedAt", "taskUpdatedAt", "generationOutputCount", "errorDetails", "generationErrorCode",
			"resourceReloadAvailable", "failedPromptFingerprint",
		} {
			delete(metadata, field)
		}
	}
}

func canvasValueHasPurgedReference(value any, prefix string, stale map[canvasResourceReferencePath]struct{}) bool {
	refs := make([]canvasResourceReferencePath, 0)
	walkDocumentResourceReferencePaths(value, "", prefix, &refs)
	for _, ref := range refs {
		if _, exists := stale[ref]; exists {
			return true
		}
	}
	return false
}

func canvasPurgedResourceIDForField(field, value string) string {
	lower := strings.ToLower(strings.TrimSpace(field))
	switch lower {
	case "resourceid", "resource_id", "resourceids", "sampleresourceid", "referenceresourceid", "referenceresourceids":
		if id := storageservice.ParseResourceID(value); id != "" {
			return id
		}
		return storageservice.ValidResourceID(value)
	}
	return storageservice.ParseResourceID(value)
}

func joinCanvasReferencePath(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

func canvasReferenceArrayPath(parent string, index int, child any) string {
	if item, ok := child.(map[string]any); ok {
		if id, ok := item["id"].(string); ok && (parent == "nodes" || strings.HasSuffix(parent, ".clips") || parent == "clips") && strings.TrimSpace(id) != "" {
			return parent + "[" + strings.TrimSpace(id) + "]"
		}
	}
	return parent + "[" + fmt.Sprint(index) + "]"
}

func sortedStringSet(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
