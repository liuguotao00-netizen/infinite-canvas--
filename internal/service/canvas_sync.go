package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const canvasEditLeaseTTL = 2 * time.Minute

type CanvasEditLeaseRequest struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	Token     string `json:"token"`
	Action    string `json:"action"` // acquire | renew | release
}

type CanvasOperationsRequest struct {
	BaseRevision *int64            `json:"baseRevision"`
	MutationID   string            `json:"mutationId"`
	Operations   []CanvasOperation `json:"operations"`
	EditProofs   []CanvasEditProof `json:"editProofs"`
}

type CanvasEditProof struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	Token     string `json:"token"`
}

func revisionConflict(current int64) error {
	err := kernel.NewAppError(http.StatusConflict, "画布版本冲突，请刷新后重试")
	err.Details = map[string]any{"revision": current, "reason": "canvas_revision_conflict", "errorCode": "canvas_revision_conflict"}
	return err
}

// CanvasSyncStatus 当前 revision + 有效租约。
func CanvasSyncStatus(ctx context.Context, canvasID string) (map[string]any, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	canvasID = strings.TrimSpace(canvasID)
	project, found, err := repository.FindUserCanvasProject(user.ID, canvasID)
	if err != nil {
		return nil, err
	}
	revision := int64(1)
	if found {
		revision = project.Revision
		if revision < 1 {
			revision = 1
		}
	}
	now := time.Now().UTC()
	leases, err := repository.ListCanvasEditLeases(user.ID, canvasID, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision":   revision,
		"leases":     leases,
		"exists":     found && project.DeletedAt == "",
		"serverTime": now.Format(time.RFC3339Nano),
	}, nil
}

// ChangeCanvasEditLease 获取/续期/释放节点编辑租约。
func ChangeCanvasEditLease(ctx context.Context, canvasID string, req CanvasEditLeaseRequest) (map[string]any, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	canvasID = strings.TrimSpace(canvasID)
	nodeID := strings.TrimSpace(req.NodeID)
	sessionID := strings.TrimSpace(req.SessionID)
	if canvasID == "" || nodeID == "" || sessionID == "" {
		return nil, errors.New("缺少画布或节点会话信息")
	}
	now := time.Now().UTC()
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "acquire"
	}
	switch action {
	case "release":
		_ = repository.DeleteCanvasEditLease(user.ID, canvasID, nodeID, sessionID, strings.TrimSpace(req.Token))
		return map[string]any{"released": true, "serverTime": now.Format(time.RFC3339Nano)}, nil
	case "acquire", "renew":
		existing, err := repository.GetCanvasEditLease(user.ID, canvasID, nodeID)
		if err == nil && existing.ExpiresAt.After(now) && (existing.SessionID != sessionID || (req.Token != "" && existing.Token != req.Token)) {
			return nil, conflictReason("canvas_edit_lease_conflict", "该节点正在被其他会话编辑")
		}
		token := strings.TrimSpace(req.Token)
		if token == "" {
			token = uuid.NewString()
		}
		lease := model.CanvasEditLease{
			UserID: user.ID, CanvasID: canvasID, NodeID: nodeID,
			SessionID: sessionID, Token: token, ExpiresAt: now.Add(canvasEditLeaseTTL),
		}
		if err := repository.UpsertCanvasEditLease(lease); err != nil {
			return nil, err
		}
		return map[string]any{
			"lease":      lease,
			"token":      token,
			"serverTime": now.Format(time.RFC3339Nano),
		}, nil
	default:
		return nil, errors.New("不支持的租约操作")
	}
}

// ApplyCanvasOperations 影策同构：整批 ops 应用到文档后一次落库；mutationId 幂等。
func ApplyCanvasOperations(ctx context.Context, canvasID string, req CanvasOperationsRequest) (map[string]any, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	canvasID = strings.TrimSpace(canvasID)
	mutationID := strings.TrimSpace(req.MutationID)
	if canvasID == "" || mutationID == "" || len(req.Operations) == 0 {
		return nil, errors.New("缺少 mutation 或操作")
	}
	if len(req.EditProofs) > 0 {
		if err := assertCanvasEditProofs(user.ID, canvasID, req.EditProofs); err != nil {
			return nil, err
		}
	}
	digest := canvasOperationsDigest(req)
	if receipt, ok, err := repository.FindCanvasMutationReceipt(user.ID, canvasID, mutationID); err != nil {
		return nil, err
	} else if ok {
		var cached map[string]any
		_ = json.Unmarshal([]byte(receipt.ResultJSON), &cached)
		if cached == nil {
			cached = map[string]any{}
		}
		cached["revision"] = receipt.Revision
		cached["mutationId"] = mutationID
		cached["replayed"] = true
		return cached, nil
	}

	existing, found, err := repository.FindUserCanvasProject(user.ID, canvasID)
	if err != nil {
		return nil, err
	}
	currentRev := int64(0)
	doc := map[string]any{}
	if found && existing.DeletedAt == "" {
		currentRev = existing.Revision
		if currentRev < 1 {
			currentRev = 1
		}
		if strings.TrimSpace(existing.ProjectData) != "" {
			if err := json.Unmarshal([]byte(existing.ProjectData), &doc); err != nil {
				return nil, errors.New("画布项目数据无效")
			}
		}
	}
	isCreate := !found || existing.DeletedAt != ""
	if !isCreate {
		if req.BaseRevision == nil || *req.BaseRevision != currentRev {
			return nil, revisionConflict(currentRev)
		}
	}

	if err := applyCanvasOperationBatch(doc, canvasID, req.Operations); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	project, err := canvasProjectFromRaw(user.ID, raw)
	if err != nil {
		// create_canvas 可能尚未带齐 createdAt/updatedAt；补齐后再解析
		if doc["createdAt"] == nil || doc["createdAt"] == "" {
			doc["createdAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		}
		if doc["updatedAt"] == nil || doc["updatedAt"] == "" {
			doc["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		}
		raw, _ = json.Marshal(doc)
		project, err = canvasProjectFromRaw(user.ID, raw)
		if err != nil {
			return nil, err
		}
	}
	if err := AdmitCanvasProjectSave(user.ID, project.ID, int64(len(project.ProjectData)), isCreate); err != nil {
		return nil, err
	}
	if isCreate {
		project.Revision = 1
	} else {
		project.Revision = currentRev + 1
	}
	saved, err := repository.SaveUserCanvasProject(project)
	if err != nil {
		return nil, err
	}
	projectJSON := withCanvasProjectRevision(saved)
	result := map[string]any{
		"revision":   saved.Revision,
		"mutationId": mutationID,
		"project":    json.RawMessage(projectJSON),
	}
	// 影策响应习惯：project 内带 revision 摘要字段
	var summary map[string]any
	_ = json.Unmarshal(projectJSON, &summary)
	if summary != nil {
		result["project"] = summary
	}
	payload, _ := json.Marshal(result)
	_ = repository.SaveCanvasMutationReceipt(model.CanvasMutationReceipt{
		ID: uuid.NewString(), UserID: user.ID, CanvasID: canvasID, MutationID: mutationID,
		PayloadDigest: digest, ResultJSON: string(payload), Revision: saved.Revision, CreatedAt: time.Now().UTC(),
	})
	return result, nil
}

func assertCanvasEditProofs(userID, canvasID string, proofs []CanvasEditProof) error {
	now := time.Now().UTC()
	for _, proof := range proofs {
		nodeID := strings.TrimSpace(proof.NodeID)
		sessionID := strings.TrimSpace(proof.SessionID)
		token := strings.TrimSpace(proof.Token)
		if nodeID == "" || sessionID == "" || token == "" {
			return conflictReason("canvas_edit_lease_conflict", "编辑租约凭证无效")
		}
		lease, err := repository.GetCanvasEditLease(userID, canvasID, nodeID)
		if err != nil || lease.SessionID != sessionID || lease.Token != token || !lease.ExpiresAt.After(now) {
			return conflictReason("canvas_edit_lease_conflict", "编辑租约已失效")
		}
	}
	return nil
}

func canvasOperationsDigest(req CanvasOperationsRequest) string {
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
