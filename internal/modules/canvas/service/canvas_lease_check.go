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

// CheckCanvasEditLeases 按节点+字段维度校验编辑租约：
// 活跃租约仅在其绑定的字段（空 field 表示整节点）发生变化时约束写入；
// 提交的 proof 必须与租约的 session/token 完全匹配，同节点不同字段互不阻塞。
func CheckCanvasEditLeases(tx *gorm.DB, ownerKey string, before canvasmodel.CanvasProject, after *canvasmodel.CanvasProject, proofs []canvasmodel.CanvasEditProof) error {
	leases, err := canvasrepo.ListCanvasEditLeasesTx(tx, ownerKey, before.ID, time.Now().UTC())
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
	changes := map[string]map[string]bool{}
	for id := range oldNodes {
		if canvasLeaseTextChanged(oldNodes[id], newNodes[id]) {
			changes[id] = canvasLeaseChangedFields(oldNodes[id], newNodes[id])
		}
	}
	for id := range newNodes {
		if _, seen := changes[id]; seen {
			continue
		}
		if canvasLeaseTextChanged(oldNodes[id], newNodes[id]) {
			changes[id] = canvasLeaseChangedFields(oldNodes[id], newNodes[id])
		}
	}
	// 持有租约的字段发生变化时，必须由对应会话凭据确认。
	for _, lease := range leases {
		changed, ok := changes[lease.NodeID]
		if !ok || !canvasLeaseFieldChanged(changed, lease.Field) {
			continue
		}
		matched := false
		for _, proof := range proofs {
			if proof.NodeID != lease.NodeID || proof.SessionID != lease.SessionID || proof.Token != lease.Token {
				continue
			}
			if !canvasmodel.CanvasLeaseFieldsConflict(proof.Field, lease.Field) {
				continue
			}
			matched = true
			break
		}
		if !matched {
			return ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "该节点正在被其他会话编辑")
		}
	}
	// proof 声明要写变化的字段时，也必须真实持有对应租约。
	for _, proof := range proofs {
		changed, ok := changes[proof.NodeID]
		if !ok || (proof.Field != "" && !canvasLeaseFieldChanged(changed, proof.Field)) {
			continue
		}
		matched := false
		for _, lease := range leases {
			if lease.NodeID != proof.NodeID || lease.Token != proof.Token || lease.SessionID != proof.SessionID {
				continue
			}
			if !canvasmodel.CanvasLeaseFieldsConflict(proof.Field, lease.Field) {
				continue
			}
			matched = true
			break
		}
		if !matched {
			return ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "该节点正在被其他会话编辑")
		}
	}
	return nil
}

func canvasLeaseFieldChanged(changed map[string]bool, field string) bool {
	if len(changed) == 0 {
		return false
	}
	if changed["*"] {
		return true
	}
	normalized := canvasmodel.NormalizeCanvasLeaseField(field)
	if normalized == "" {
		return true
	}
	for key, value := range changed {
		if value && canvasmodel.NormalizeCanvasLeaseField(key) == normalized {
			return true
		}
	}
	return false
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

func canvasLeaseChangedFields(before, after map[string]any) map[string]bool {
	changed := map[string]bool{}
	if before == nil || after == nil {
		if !reflect.DeepEqual(before, after) {
			changed["*"] = true
		}
		return changed
	}
	if !reflect.DeepEqual(before["title"], after["title"]) {
		changed["title"] = true
	}
	b, _ := before["metadata"].(map[string]any)
	a, _ := after["metadata"].(map[string]any)
	for _, field := range []string{"content", "richText", "prompt", "composerContent"} {
		if (field == "content" || field == "richText") && before["type"] != "text" && before["type"] != "markdown" && before["type"] != "script" {
			continue
		}
		if !reflect.DeepEqual(b[field], a[field]) {
			changed[field] = true
			changed["metadata."+field] = true
		}
	}
	bs, _ := b["generationSpec"].(map[string]any)
	as, _ := a["generationSpec"].(map[string]any)
	if !reflect.DeepEqual(bs["prompt"], as["prompt"]) {
		changed["generationSpec.prompt"] = true
		changed["metadata.generationSpec.prompt"] = true
	}
	return changed
}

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
