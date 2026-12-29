package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mfncanvas/internal/modules/canvas/document"
	canvasdto "mfncanvas/internal/modules/canvas/dto"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"strings"
)

type CanvasEditLeaseRequest struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	Token     string `json:"token"`
	Action    string `json:"action"` // acquire | renew | release
}

type CanvasOperationsRequest struct {
	MutationID   string                        `json:"mutationId"`
	BaseRevision int64                         `json:"baseRevision,omitempty"`
	Operations   []document.Operation          `json:"operations"`
	EditProofs   []canvasmodel.CanvasEditProof `json:"editProofs"`
}

// CanvasAgentActivityView 是 sync-status 的 Agent 活动只读投影：只含控制字段，不加载会话正文。
type CanvasAgentActivityView struct {
	RunID          string `json:"runId"`
	Status         string `json:"status"`
	CleanupPending bool   `json:"cleanupPending"`
}

// CanvasEditLeaseView 是租约列表投影：只含节点、会话与期限，凭证只返回给持有者。
type CanvasEditLeaseView struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	ExpiresAt string `json:"expiresAt"`
}

// CanvasSyncStatusView 画布同步状态、有效租约与 Agent 活动投影。
type CanvasSyncStatusView struct {
	Revision   int64                    `json:"revision"`
	Exists     bool                     `json:"exists"`
	ServerTime string                   `json:"serverTime"`
	Leases     []CanvasEditLeaseView    `json:"leases"`
	Agent      *CanvasAgentActivityView `json:"agent"`
}

// CanvasEditLeaseResult 租约变更结果。
type CanvasEditLeaseResult struct {
	Lease      *canvasdto.CanvasEditLease `json:"lease,omitempty"`
	Token      string                     `json:"token,omitempty"`
	Released   bool                       `json:"released,omitempty"`
	ServerTime string                     `json:"serverTime"`
}

// CanvasOperationsResult 画布操作应用结果：
// 常规快路径（!Merged && !Repaired && !Replayed）不返回 Project 以消除数 MB 下行响应放大，
// 并发合并、断链修复或幂等重放时附带完整 Project 供客户端立即对齐。
type CanvasOperationsResult struct {
	Revision   int64           `json:"revision"`
	MutationID string          `json:"mutationId,omitempty"`
	CreatedAt  string          `json:"createdAt,omitempty"`
	UpdatedAt  string          `json:"updatedAt,omitempty"`
	Replayed   bool            `json:"replayed,omitempty"`
	Merged     bool            `json:"merged,omitempty"`
	Repaired   bool            `json:"repaired,omitempty"`
	Project    json.RawMessage `json:"project,omitempty"`
}

// CanvasMutationReceiptSummary 是 canvas_mutation_receipts.result_json 中落库的轻量摘要：
// 绝不持久化整份画布文档，避免回执表随编辑次数线性膨胀。
type CanvasMutationReceiptSummary struct {
	ID         string `json:"id"`
	Title      string `json:"title,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
	Revision   int64  `json:"revision"`
	MutationID string `json:"mutationId,omitempty"`
}

type canvasMutationReceiptEnvelope struct {
	Summary CanvasMutationReceiptSummary `json:"summary"`
}

// EncodeCanvasOperationsReceipt 将画布操作回执编码为仅含轻量摘要的 JSON。
func EncodeCanvasOperationsReceipt(summary CanvasMutationReceiptSummary) (string, error) {
	encoded, err := json.Marshal(canvasMutationReceiptEnvelope{Summary: summary})
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// CanvasOperationsDigest 是封存业务身份摘要：账号与画布由请求作用域承载，
// 摘要覆盖 mutationId、baseRevision、操作顺序、目标及前后值；临时 editProofs 不属于业务摘要。
// 临时凭证失效后按原业务身份重取凭证重放时摘要保持不变。
func CanvasOperationsDigest(req CanvasOperationsRequest) string {
	req.EditProofs = nil
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// DecodeCanvasOperationsReceipt 严格解码画布变更轻量摘要回执（仅接受 canvasMutationReceiptEnvelope 格式）。
func DecodeCanvasOperationsReceipt(raw string, result *CanvasOperationsResult) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("canvas mutation receipt requires a committed result")
	}
	var envelope canvasMutationReceiptEnvelope
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
		return err
	}
	if envelope.Summary.ID == "" && envelope.Summary.Revision <= 0 && envelope.Summary.MutationID == "" {
		return errors.New("canvas mutation receipt requires a valid summary envelope")
	}
	result.Revision = envelope.Summary.Revision
	result.MutationID = envelope.Summary.MutationID
	result.CreatedAt = envelope.Summary.CreatedAt
	result.UpdatedAt = envelope.Summary.UpdatedAt
	return nil
}
