package service

import (
	"encoding/json"
	"reflect"
	"time"

	"gorm.io/gorm"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func checkCanvasEditLeases(tx *gorm.DB, ownerKey string, before model.CanvasProject, after *model.CanvasProject, proofs []CanvasEditProof) error {
	leases, err := repository.ListCanvasEditLeasesTx(tx, ownerKey, before.ID, time.Now().UTC())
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
	byNode := map[string]model.CanvasEditLease{}
	for _, lease := range leases {
		byNode[lease.NodeID] = lease
	}
	for _, proof := range proofs {
		if !canvasLeaseTextChanged(oldNodes[proof.NodeID], newNodes[proof.NodeID]) {
			continue
		}
		lease, exists := byNode[proof.NodeID]
		if !exists || lease.Token != proof.Token || lease.SessionID != proof.SessionID {
			return conflictReason(kernel.ReasonCanvasEditLeaseConflict, "该节点正在被其他会话编辑")
		}
	}
	for _, lease := range leases {
		if after != nil && !canvasLeaseTextChanged(oldNodes[lease.NodeID], newNodes[lease.NodeID]) {
			continue
		}
		matched := false
		for _, proof := range proofs {
			if proof.NodeID == lease.NodeID && proof.SessionID == lease.SessionID && proof.Token == lease.Token {
				matched = true
				break
			}
		}
		if !matched {
			return conflictReason(kernel.ReasonCanvasEditLeaseConflict, "该节点正在被其他会话编辑")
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
