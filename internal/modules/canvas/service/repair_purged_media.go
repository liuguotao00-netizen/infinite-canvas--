package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	canvasdoc "mfncanvas/internal/modules/canvas/document"
	storageservice "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/shared/anchorcard"
	sharedassets "mfncanvas/internal/shared/assets"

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
// 安全边界：仅允许修复在服务端已持久化旧文档（before）相同路径上原本就存在的失效引用；
// 本次写入新引入或移动路径的无效/跨用户资源引用绝不静默剥离或重绑，仍由 validateMediaTx 严格拒绝。
func RepairPurgedCanvasMediaOnSave(tx *gorm.DB, ownerKey string, before, candidate json.RawMessage, activeAssets ...ActiveAssetsLoader) (json.RawMessage, error) {
	if tx == nil || len(before) == 0 || len(candidate) == 0 {
		return candidate, nil
	}
	var beforeDoc map[string]any
	if err := json.Unmarshal(before, &beforeDoc); err != nil {
		return nil, fmt.Errorf("读取已保存画布资源引用失败: %w", err)
	}
	var candidateDoc map[string]any
	if err := json.Unmarshal(candidate, &candidateDoc); err != nil {
		return nil, fmt.Errorf("读取待保存画布资源引用失败: %w", err)
	}
	nextDoc, repaired, _, err := RepairPurgedCanvasMediaOnSaveDoc(tx, ownerKey, beforeDoc, candidateDoc, activeAssets...)
	if err != nil {
		return nil, err
	}
	if !repaired {
		return candidate, nil
	}
	return json.Marshal(nextDoc)
}

// RepairPurgedCanvasMediaOnSaveDoc 直接基于已解析的内存 beforeDoc/candidateDoc 执行历史断链修复与共享素材重绑：
// 零重复 json.Unmarshal / json.Marshal；若已查询过本事务内的 ready 资源集则一并返回供 validateMedia 复用。
func RepairPurgedCanvasMediaOnSaveDoc(
	tx *gorm.DB,
	ownerKey string,
	beforeDoc, candidateDoc map[string]any,
	activeAssets ...ActiveAssetsLoader,
) (map[string]any, bool, map[string]struct{}, error) {
	if tx == nil || beforeDoc == nil || candidateDoc == nil {
		return candidateDoc, false, nil, nil
	}
	previous := collectDocResourceReferencePaths(beforeDoc)
	if len(previous) == 0 {
		return candidateDoc, false, nil, nil
	}
	oldReferences := make(map[canvasResourceReferencePath]struct{}, len(previous))
	oldResourceIDs := make(map[string]struct{}, len(previous))
	for _, ref := range previous {
		oldReferences[ref] = struct{}{}
		oldResourceIDs[ref.id] = struct{}{}
	}
	current := collectDocResourceReferencePaths(candidateDoc)
	allIDs := make(map[string]struct{}, len(oldResourceIDs)+len(current))
	for id := range oldResourceIDs {
		allIDs[id] = struct{}{}
	}
	for _, ref := range current {
		allIDs[ref.id] = struct{}{}
	}
	ready, err := storageservice.ReadyResourceIDs(tx, ownerKey, sortedStringSet(allIDs))
	if err != nil {
		return nil, false, nil, err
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
	workingDoc := candidateDoc
	repaired := false
	if len(stale) > 0 {
		if sanitized, ok := sanitizePurgedCanvasValue(candidateDoc, "", "", stale).(map[string]any); ok {
			workingDoc = sanitized
		}
		resetPurgedCanvasNodeTaskBindings(workingDoc, beforeDoc, stale, ready)
		reconcilePurgedAnchorCardNodes(workingDoc, stale)
		repaired = true
	}
	var loader ActiveAssetsLoader
	if len(activeAssets) > 0 {
		loader = activeAssets[0]
	}
	if loader != nil {
		rebound, err := rebindDeletedCanvasAssetsDoc(tx, ownerKey, beforeDoc, workingDoc, ready, loader)
		if err != nil {
			return nil, false, nil, err
		}
		if rebound {
			repaired = true
		}
	}
	return workingDoc, repaired, ready, nil
}

// rebindDeletedCanvasAssetsDoc 当画布节点已持久化的 assetId 已被删除（或不再指向该资源），
// 但底层 resource 仍属本人 ready 状态时，优先自动重绑到同一用户的另一关联活跃素材；
// 若已无其他活跃素材行引用该资源，则清除陈旧 metadata.assetId 并保留有效 resource，解除 409 锁死。
func rebindDeletedCanvasAssetsDoc(
	tx *gorm.DB,
	ownerKey string,
	beforeDoc map[string]any,
	document map[string]any,
	ready map[string]struct{},
	loadActiveAssets ActiveAssetsLoader,
) (bool, error) {
	if loadActiveAssets == nil {
		return false, nil
	}
	previous, _ := CanvasMediaAssetReferencesFromDoc(beforeDoc)
	if len(previous) == 0 {
		return false, nil
	}
	current, _ := CanvasMediaAssetReferencesFromDoc(document)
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
	apply := func(node map[string]any) bool {
		if node == nil || canvasStringValue(node["id"]) != nodeID {
			return false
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
	switch nodes := root["nodes"].(type) {
	case []map[string]any:
		for _, node := range nodes {
			if apply(node) {
				return true
			}
		}
	case []any:
		for _, value := range nodes {
			node, _ := value.(map[string]any)
			if apply(node) {
				return true
			}
		}
	}
	return false
}

func collectDocResourceReferencePaths(doc any) []canvasResourceReferencePath {
	refs := make([]canvasResourceReferencePath, 0)
	walkDocumentResourceReferencePaths(doc, "", "", &refs)
	return refs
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
				if ids := canvasPurgedResourceIDsForField(key, text); len(ids) > 0 {
					for _, id := range ids {
						*into = append(*into, canvasResourceReferencePath{path: childPath, id: id})
					}
					continue
				}
			}
			walkDocumentResourceReferencePaths(child, key, childPath, into)
		}
	case []any:
		for index, child := range item {
			childPath := canvasReferenceArrayPath(path, index, child)
			if text, ok := child.(string); ok {
				if ids := canvasPurgedResourceIDsForField(parentKey, text); len(ids) > 0 {
					for _, id := range ids {
						*into = append(*into, canvasResourceReferencePath{path: childPath, id: id})
					}
					continue
				}
			}
			walkDocumentResourceReferencePaths(child, parentKey, childPath, into)
		}
	case []map[string]any:
		for index, child := range item {
			childPath := canvasReferenceArrayPath(path, index, child)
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
				cleaned, drop := sanitizePurgedStringAtPath(key, childPath, text, stale)
				if drop {
					continue
				}
				result[key] = cleaned
				continue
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
				cleaned, drop := sanitizePurgedStringAtPath(parentKey, childPath, text, stale)
				if drop {
					continue
				}
				result = append(result, cleaned)
				continue
			}
			result = append(result, sanitizePurgedCanvasValue(child, parentKey, childPath, stale))
		}
		return result
	case []map[string]any:
		result := make([]any, 0, len(item))
		for index, child := range item {
			childPath := canvasReferenceArrayPath(path, index, child)
			if parentKey == "mediaVersions" && canvasValueHasPurgedReference(child, childPath, stale) {
				continue
			}
			result = append(result, sanitizePurgedCanvasValue(child, parentKey, childPath, stale))
		}
		return result
	default:
		return value
	}
}

func docNodesSlice(root map[string]any) []map[string]any {
	if root == nil {
		return nil
	}
	switch raw := root["nodes"].(type) {
	case []map[string]any:
		return raw
	case []any:
		out := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			if node, ok := item.(map[string]any); ok && node != nil {
				out = append(out, node)
			}
		}
		return out
	default:
		return nil
	}
}

func resetPurgedCanvasNodeTaskBindings(document, previousDocument any, stale map[canvasResourceReferencePath]struct{}, ready map[string]struct{}) {
	root, ok := document.(map[string]any)
	if !ok {
		return
	}
	previousRoot, _ := previousDocument.(map[string]any)
	previousNodes := docNodesSlice(previousRoot)
	previousMetadata := make(map[string]map[string]any, len(previousNodes))
	for _, node := range previousNodes {
		id, _ := node["id"].(string)
		metadata, _ := node["metadata"].(map[string]any)
		if id != "" && metadata != nil {
			previousMetadata[id] = metadata
		}
	}
	nodes := docNodesSlice(root)
	for _, node := range nodes {
		if !isCanvasMediaKind(canvasStringValue(node["type"])) {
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
		// 非瞬态媒体绑定键：主媒体已被强删且无替代媒体时必须清除资产绑定，并将节点状态复位为 idle。
		delete(metadata, "assetId")
		metadata["status"] = "idle"
		// 所有运行态/瞬态任务与交付键统一复用 document.IsRuntimeTransientNodeMetadataKey 单源清单，避免漂移。
		for key := range metadata {
			if canvasdoc.IsRuntimeTransientNodeMetadataKey(key) {
				delete(metadata, key)
			}
		}
	}
}

// reconcilePurgedAnchorCardNodes 在角色卡/商品卡节点的嵌套资源槽位被历史强删断链剥离后，
// 保留卡片节点本身，通过 anchorcard.Normalize* 重新对齐有效的 selectedOutfitId 与 activeImageIds。
func reconcilePurgedAnchorCardNodes(document any, stale map[canvasResourceReferencePath]struct{}) {
	root, ok := document.(map[string]any)
	if !ok || len(stale) == 0 {
		return
	}
	for _, node := range docNodesSlice(root) {
		nodeType := canvasStringValue(node["type"])
		if nodeType != "character" && nodeType != "product" {
			continue
		}
		nodeID := canvasStringValue(node["id"])
		prefix := "nodes[" + nodeID + "].metadata."
		touched := false
		for ref := range stale {
			if strings.HasPrefix(ref.path, prefix) {
				touched = true
				break
			}
		}
		if !touched {
			continue
		}
		metadata, _ := node["metadata"].(map[string]any)
		if metadata == nil {
			continue
		}
		switch nodeType {
		case "character":
			if raw, ok := metadata["characterCard"].(map[string]any); ok && raw != nil {
				card := anchorcard.ParseCharacterCardFromMap(raw)
				metadata["characterCard"] = anchorcard.CharacterToMap(card)
			}
		case "product":
			if raw, ok := metadata["productCard"].(map[string]any); ok && raw != nil {
				card := anchorcard.ParseProductCardFromMap(raw)
				// 强删断链自愈：紧凑过滤失去图片载荷的空槽位并修正 activeImageIds，
				// 若全部图片均失效则回退保留 1 个干净占位槽。
				compacted := make([]anchorcard.ProductImage, 0, len(card.Images))
				validIDs := make(map[string]struct{}, len(card.Images))
				for _, img := range card.Images {
					if strings.TrimSpace(img.StorageKey) != "" || strings.TrimSpace(img.PreviewURL) != "" {
						compacted = append(compacted, img)
						validIDs[img.ID] = struct{}{}
					}
				}
				if len(compacted) == 0 && len(card.Images) > 0 {
					fallback := card.Images[0]
					fallback.StorageKey = ""
					fallback.PreviewURL = ""
					compacted = []anchorcard.ProductImage{fallback}
				}
				card.Images = compacted
				filteredActive := make([]string, 0, len(card.ActiveImageIds))
				for _, id := range card.ActiveImageIds {
					if _, ok := validIDs[id]; ok {
						filteredActive = append(filteredActive, id)
					}
				}
				if len(filteredActive) == 0 && len(validIDs) > 0 {
					filteredActive = append(filteredActive, compacted[0].ID)
				}
				card.ActiveImageIds = filteredActive
				metadata["productCard"] = anchorcard.ProductToMap(anchorcard.NormalizeProductCard(card, true))
			}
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

func isCanvasBareResourceIDField(field string) bool {
	switch strings.ToLower(strings.TrimSpace(field)) {
	case "resourceid", "resource_id", "resourceids", "resourcekey", "resource_key", "sampleresourceid", "referenceresourceid", "referenceresourceids":
		return true
	default:
		return false
	}
}

func canvasPurgedResourceIDsForField(field, value string) []string {
	if isCanvasBareResourceIDField(field) {
		return sharedassets.ExtractResourceIDsFromDirectValues(value)
	}
	return sharedassets.ExtractResourceIDsFromAny(value)
}

// sanitizePurgedStringAtPath 对命中历史断链集合的字符串值执行精准剥离：
// 裸 ID 或整串即为失效 URL 时返回 drop=true 移除该键；多 URL 文本/Markdown 仅移除失效 URL 并保留健康 URL 与正文。
func sanitizePurgedStringAtPath(field, path, text string, stale map[canvasResourceReferencePath]struct{}) (string, bool) {
	ids := canvasPurgedResourceIDsForField(field, text)
	if len(ids) == 0 {
		return text, false
	}
	staleIDs := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, remove := stale[canvasResourceReferencePath{path: path, id: id}]; remove {
			staleIDs[id] = struct{}{}
		}
	}
	if len(staleIDs) == 0 {
		return text, false
	}
	if isCanvasBareResourceIDField(field) {
		if _, remove := staleIDs[strings.TrimSpace(text)]; remove {
			return "", true
		}
	}
	cleaned, changed := sharedassets.StripResourceRefsInText(text, staleIDs)
	if !changed {
		return text, false
	}
	if strings.TrimSpace(cleaned) == "" {
		return "", true
	}
	return cleaned, false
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
