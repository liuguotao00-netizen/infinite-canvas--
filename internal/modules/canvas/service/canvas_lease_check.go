package service

import (
	"reflect"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// CheckCanvasEditLeasesWithNodes 是画布写路径按节点级作者文本租约校验写入的唯一权威入口：
// 同一节点的标题、文本节点 content/richText、提示词 prompt/composerContent/generationSpec.prompt 共享一份租约；
// 零活跃租约且无凭据时立即短路，连 loadBefore 回调都不会执行；存在租约时仅比对目标 nodeID 集合。
func CheckCanvasEditLeasesWithNodes(
	tx *gorm.DB,
	ownerKey, canvasID string,
	afterNodes []map[string]any,
	loadBeforeNodes func() ([]map[string]any, error),
	proofs []canvasmodel.CanvasEditProof,
) error {
	now := time.Now().UTC()
	leases, err := canvasrepo.ListCanvasEditLeasesTx(tx, ownerKey, canvasID, now)
	if err != nil {
		return err
	}
	if len(leases) == 0 && len(proofs) == 0 {
		return nil
	}
	watched := collectWatchedLeaseNodeIDs(leases, proofs)
	var beforeList []map[string]any
	if loadBeforeNodes != nil {
		beforeList, err = loadBeforeNodes()
		if err != nil {
			return err
		}
	}
	oldNodes := indexWatchedLeaseNodes(beforeList, watched)
	newNodes := indexWatchedLeaseNodes(afterNodes, watched)
	return verifyCanvasEditLeases(leases, proofs, oldNodes, newNodes, now)
}

func collectWatchedLeaseNodeIDs(leases []canvasmodel.CanvasEditLease, proofs []canvasmodel.CanvasEditProof) map[string]struct{} {
	watched := make(map[string]struct{}, len(leases)+len(proofs))
	for _, lease := range leases {
		if lease.NodeID != "" {
			watched[lease.NodeID] = struct{}{}
		}
	}
	for _, proof := range proofs {
		if proof.NodeID != "" {
			watched[proof.NodeID] = struct{}{}
		}
	}
	return watched
}

func indexWatchedLeaseNodes(list []map[string]any, watched map[string]struct{}) map[string]map[string]any {
	nodes := make(map[string]map[string]any, len(watched))
	for _, node := range list {
		if id, ok := node["id"].(string); ok {
			if _, need := watched[id]; need {
				nodes[id] = node
			}
		}
	}
	return nodes
}

func verifyCanvasEditLeases(
	leases []canvasmodel.CanvasEditLease,
	proofs []canvasmodel.CanvasEditProof,
	oldNodes, newNodes map[string]map[string]any,
	now time.Time,
) error {
	changed := func(nodeID string) bool {
		return canvasLeaseTextChanged(oldNodes[nodeID], newNodes[nodeID])
	}
	byNode := make(map[string]canvasmodel.CanvasEditLease, len(leases))
	for _, lease := range leases {
		byNode[lease.NodeID] = lease
	}
	// 声明了凭证的节点必须真实持有活跃租约，且同一节点只有一份作者文本租约。
	for _, proof := range proofs {
		if !changed(proof.NodeID) {
			continue
		}
		lease, exists := byNode[proof.NodeID]
		if !exists || !canvasmodel.CanvasLeaseActive(lease, now) || !canvasmodel.CanvasLeaseCredentialMatches(lease, proof) {
			return ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "该节点正在被其他会话编辑")
		}
	}
	// 节点存在活跃租约时，修改受保护文本必须携带同一 sessionId + token 的凭证。
	for _, lease := range leases {
		if !changed(lease.NodeID) {
			continue
		}
		matched := false
		for _, proof := range proofs {
			if proof.NodeID == lease.NodeID && canvasmodel.CanvasLeaseCredentialMatches(lease, proof) {
				matched = true
				break
			}
		}
		if !matched {
			return ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "该节点正在被其他会话编辑")
		}
	}
	return nil
}

// canvasLeaseTextChanged 判断节点的作者文本是否变化；节点新增/删除视为受保护变化。
func canvasLeaseTextChanged(before, after map[string]any) bool {
	if before == nil || after == nil {
		return !reflect.DeepEqual(before, after)
	}
	if !reflect.DeepEqual(before["title"], after["title"]) {
		return true
	}
	b, _ := before["metadata"].(map[string]any)
	a, _ := after["metadata"].(map[string]any)
	for _, field := range []string{"content", "richText", "prompt", "composerContent"} {
		if (field == "content" || field == "richText") && before["type"] != "text" && before["type"] != "markdown" && before["type"] != "script" {
			continue
		}
		if !reflect.DeepEqual(b[field], a[field]) {
			return true
		}
	}
	bs, _ := b["generationSpec"].(map[string]any)
	as, _ := a["generationSpec"].(map[string]any)
	if !reflect.DeepEqual(bs["prompt"], as["prompt"]) {
		return true
	}
	return false
}
