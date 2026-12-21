package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"strings"
)

type CanvasEditLeaseRequest struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	Token     string `json:"token"`
	Field     string `json:"field,omitempty"` // 字段级租约维度；空串表示整节点租约
	Action    string `json:"action"`          // acquire | renew | release
}

type CanvasOperationsRequest struct {
	MutationID string                        `json:"mutationId"`
	Operations []document.Operation          `json:"operations"`
	EditProofs []canvasmodel.CanvasEditProof `json:"editProofs"`
}

// CanvasSyncStatusView 画布同步状态与有效租约。
type CanvasSyncStatusView struct {
	Revision   int64                         `json:"revision"`
	Exists     bool                          `json:"exists"`
	ServerTime string                        `json:"serverTime"`
	Leases     []canvasmodel.CanvasEditLease `json:"leases"`
}

// CanvasEditLeaseResult 租约变更结果。
type CanvasEditLeaseResult struct {
	Lease      *canvasmodel.CanvasEditLease `json:"lease,omitempty"`
	Token      string                       `json:"token,omitempty"`
	Released   bool                         `json:"released,omitempty"`
	ServerTime string                       `json:"serverTime"`
}

// CanvasOperationsResult 画布操作应用结果。
type CanvasOperationsResult struct {
	Revision   int64           `json:"revision"`
	MutationID string          `json:"mutationId,omitempty"`
	Replayed   bool            `json:"replayed,omitempty"`
	Project    json.RawMessage `json:"project"`
}

func CanvasOperationsDigest(req CanvasOperationsRequest) string {
	req.EditProofs = nil
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func DecodeCanvasOperationsReceipt(raw string, result *CanvasOperationsResult) error {
	if strings.TrimSpace(raw) == "" {
		return errors.New("canvas mutation receipt requires a committed result")
	}
	return json.Unmarshal([]byte(raw), result)
}
