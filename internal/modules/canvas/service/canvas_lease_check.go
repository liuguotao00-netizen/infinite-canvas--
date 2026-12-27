package service

import (
	"encoding/json"
	"reflect"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// CheckCanvasEditLeases 按节点级作者文本租约校验写入：
// 同一节点的标题、文本节点 content/richText、提示词 prompt/composerContent/generationSpec.prompt 共享一份租约；
// 只有受保护文本发生变化或节点被创建/删除时才校验租约与提交凭证，纯移动、尺寸、连线、媒体和任务进度不受阻塞。
func CheckCanvasEditLeases(tx *gorm.DB, ownerKey string, before canvasmodel.CanvasProject, after *canvasmodel.CanvasProject, proofs []canvasmodel.CanvasEditProof) error {
	now := time.Now().UTC()
	leases, err := canvasrepo.ListCanvasEditLeasesTx(tx, ownerKey, before.ID, now)
	if err != nil {
		return err
	}
	oldNodes, err := canvasLeaseNodes(before.ProjectData)
	if err != nil {
		return err
	}
	newNodes := map[string]map[string]any{}
	if after != nil {
		newNodes, err = canvasLeaseNodes(after.ProjectData)
		if err != nil {
			return err
		}
	}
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

func canvasLeaseNodes(raw string) (map[string]map[string]any, error) {
	var document struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		return nil, err
	}
	nodes := map[string]map[string]any{}
	for _, node := range document.Nodes {
		if id, ok := node["id"].(string); ok {
			nodes[id] = node
		}
	}
	return nodes, nil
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
