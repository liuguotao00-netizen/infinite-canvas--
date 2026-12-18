package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type CanvasEditLeaseRequest struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	Token     string `json:"token"`
	Action    string `json:"action"` // acquire | renew | release
}

type CanvasOperationsRequest struct {
	BaseRevision          *int64                  `json:"baseRevision"`
	MutationID            string                  `json:"mutationId"`
	Operations            []CanvasOperation       `json:"operations"`
	EditProofs            []model.CanvasEditProof `json:"editProofs"`
	TrustedServerMutation bool                    `json:"-"`
}

type CanvasEditProof = model.CanvasEditProof

// CanvasSyncStatusView 画布同步状态与有效租约。
type CanvasSyncStatusView struct {
	Revision   int64                   `json:"revision"`
	Exists     bool                    `json:"exists"`
	ServerTime string                  `json:"serverTime"`
	Leases     []model.CanvasEditLease `json:"leases"`
	Agent      any                     `json:"agent"`
}

// CanvasSyncStatus 当前 revision + 有效租约。无 cloud agent 时 agent 为 null。
func CanvasSyncStatus(ctx context.Context, canvasID string) (CanvasSyncStatusView, error) {
	ownerKey, err := CanvasOwnerKey(ctx)
	if err != nil {
		return CanvasSyncStatusView{}, err
	}
	canvasID = strings.TrimSpace(canvasID)
	project, found, err := repository.FindUserCanvasProject(ownerKey, canvasID)
	if err != nil {
		return CanvasSyncStatusView{}, err
	}
	revision := int64(1)
	if found {
		revision = project.Revision
		if revision < 1 {
			revision = 1
		}
	}
	now := time.Now().UTC()
	leases, err := repository.ListCanvasEditLeases(ownerKey, canvasID, now)
	if err != nil {
		return CanvasSyncStatusView{}, err
	}
	if leases == nil {
		leases = []model.CanvasEditLease{}
	}
	return CanvasSyncStatusView{
		Revision:   revision,
		Exists:     found && project.DeletedAt == "",
		ServerTime: now.Format(time.RFC3339Nano),
		Leases:     leases,
		Agent:      nil,
	}, nil
}

// CanvasEditLeaseResult 租约变更结果。
type CanvasEditLeaseResult struct {
	Lease      *model.CanvasEditLease `json:"lease,omitempty"`
	Token      string                 `json:"token,omitempty"`
	Released   bool                   `json:"released,omitempty"`
	ServerTime string                 `json:"serverTime"`
}

// ChangeCanvasEditLease 获取/续期/释放节点编辑租约。画布必须已存在；release/renew 必须凭据命中。
func ChangeCanvasEditLease(ctx context.Context, canvasID string, req CanvasEditLeaseRequest) (CanvasEditLeaseResult, error) {
	ownerKey, err := CanvasOwnerKey(ctx)
	if err != nil {
		return CanvasEditLeaseResult{}, err
	}
	canvasID = strings.TrimSpace(canvasID)
	proof := model.CanvasEditProof{
		NodeID:    strings.TrimSpace(req.NodeID),
		SessionID: strings.TrimSpace(req.SessionID),
		Token:     strings.TrimSpace(req.Token),
	}
	if canvasID == "" || proof.NodeID == "" || len(proof.NodeID) > 160 || proof.SessionID == "" || len(proof.SessionID) > 160 || len(proof.Token) > 80 {
		return CanvasEditLeaseResult{}, kernel.BadAuthRequest("节点或浏览器标识无效")
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "acquire" && action != "renew" && action != "release" {
		return CanvasEditLeaseResult{}, kernel.BadAuthRequest("编辑租约操作无效")
	}
	now := time.Now().UTC()
	db, err := repository.DB()
	if err != nil {
		return CanvasEditLeaseResult{}, err
	}
	var lease *model.CanvasEditLease
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := repository.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
			return err
		}
		var existing model.CanvasProject
		findErr := tx.Where("user_id = ? AND id = ? AND deleted_at = ''", ownerKey, canvasID).First(&existing).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			return kernel.NotFound("画布不存在")
		}
		if findErr != nil {
			return findErr
		}
		changed, changeErr := repository.ChangeCanvasEditLeaseTx(tx, ownerKey, canvasID, proof, action, uuid.NewString(), now)
		if changeErr != nil {
			return changeErr
		}
		lease = changed
		return nil
	})
	if errors.Is(err, repository.ErrCanvasEditLease) {
		return CanvasEditLeaseResult{}, conflictReason(kernel.ReasonCanvasEditLeaseConflict, err.Error())
	}
	if err != nil {
		return CanvasEditLeaseResult{}, err
	}
	result := CanvasEditLeaseResult{ServerTime: now.Format(time.RFC3339Nano)}
	if lease != nil {
		result.Lease = lease
		result.Token = lease.Token
	} else {
		result.Released = true
	}
	return result, nil
}

// CanvasOperationsResult 画布操作应用结果。
type CanvasOperationsResult struct {
	Revision   int64           `json:"revision"`
	MutationID string          `json:"mutationId,omitempty"`
	Replayed   bool            `json:"replayed,omitempty"`
	Project    json.RawMessage `json:"project"`
}

// ApplyTrustedCanvasDocuments 服务端受信写入：对投影文档做叶子 diff 后跳过媒体校验落库。
func ApplyTrustedCanvasDocuments(ctx context.Context, canvasID, mutationID string, before, after map[string]any, baseRevision int64) (CanvasOperationsResult, error) {
	operations := DiffCanvasDocuments(before, after)
	if len(operations) == 0 {
		payload, project, err := CurrentUserCanvasProject(ctx, canvasID)
		if err != nil {
			return CanvasOperationsResult{}, err
		}
		return CanvasOperationsResult{Revision: project.Revision, MutationID: strings.TrimSpace(mutationID), Project: payload}, nil
	}
	return ApplyCanvasOperations(ctx, canvasID, CanvasOperationsRequest{
		BaseRevision:          &baseRevision,
		MutationID:            mutationID,
		Operations:            operations,
		TrustedServerMutation: true,
	})
}

// ApplyCanvasOperations 整批 ops 应用到投影文档后一次落库。mutationId 先占回收据再 Finalize。
func ApplyCanvasOperations(ctx context.Context, canvasID string, req CanvasOperationsRequest) (CanvasOperationsResult, error) {
	ownerKey, err := CanvasOwnerKey(ctx)
	if err != nil {
		return CanvasOperationsResult{}, err
	}
	user, _ := UserFromContext(ctx)
	canvasID = strings.TrimSpace(canvasID)
	mutationID := strings.TrimSpace(req.MutationID)
	if canvasID == "" || len(canvasID) > 80 || mutationID == "" || len(mutationID) > 160 || len(req.Operations) == 0 || len(req.Operations) > 500 {
		return CanvasOperationsResult{}, kernel.BadAuthRequest("画布操作请求 ID、操作内容或批次大小无效")
	}
	if req.BaseRevision != nil && (*req.BaseRevision < 0 || *req.BaseRevision >= 9007199254740991) {
		return CanvasOperationsResult{}, kernel.BadAuthRequest("画布基线版本无效")
	}
	if len(req.EditProofs) > 500 {
		return CanvasOperationsResult{}, kernel.BadAuthRequest("画布编辑凭据数量超出限制")
	}
	seenProofs := make(map[string]bool, len(req.EditProofs))
	for i := range req.EditProofs {
		proof := req.EditProofs[i]
		proof.NodeID = strings.TrimSpace(proof.NodeID)
		proof.SessionID = strings.TrimSpace(proof.SessionID)
		proof.Token = strings.TrimSpace(proof.Token)
		req.EditProofs[i] = proof
		if proof.NodeID == "" || len(proof.NodeID) > 160 || proof.SessionID == "" || len(proof.SessionID) > 160 || proof.Token == "" || len(proof.Token) > 80 || seenProofs[proof.NodeID] {
			return CanvasOperationsResult{}, kernel.BadAuthRequest("画布编辑凭据无效或重复")
		}
		seenProofs[proof.NodeID] = true
	}
	if err := RequireStorageWritable(user.ID); err != nil {
		return CanvasOperationsResult{}, err
	}
	digest := canvasOperationsDigest(req)
	db, err := repository.DB()
	if err != nil {
		return CanvasOperationsResult{}, err
	}
	var result CanvasOperationsResult
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := repository.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
			return err
		}
		candidate := model.CanvasMutationReceipt{
			ID: uuid.NewString(), UserID: ownerKey, CanvasID: canvasID, MutationID: mutationID,
			PayloadDigest: digest, CreatedAt: time.Now().UTC(),
		}
		created, err := repository.TryCreateCanvasMutationReceiptTx(tx, candidate)
		if err != nil {
			return err
		}
		if !created {
			receipt, foundReceipt, err := repository.FindCanvasMutationReceiptTx(tx, ownerKey, canvasID, mutationID)
			if err != nil {
				return err
			}
			if !foundReceipt {
				return errors.New("canvas mutation receipt was not finalized")
			}
			if receipt.PayloadDigest != digest {
				return conflictReason(kernel.ReasonCanvasMutationIDReused, "同一画布请求 ID 对应的操作内容不一致")
			}
			if err := decodeCanvasOperationsReceipt(receipt.ResultJSON, &result); err != nil {
				return err
			}
			result.Revision = receipt.Revision
			result.MutationID = mutationID
			result.Replayed = true
			return nil
		}

		var existing model.CanvasProject
		findErr := tx.Where("user_id = ? AND id = ?", ownerKey, canvasID).First(&existing).Error
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}
		found := findErr == nil && existing.DeletedAt == ""
		isCreate := !found
		if isCreate && req.Operations[0].Type != "create_canvas" {
			return kernel.NotFound("画布不存在或已删除")
		}
		if !isCreate {
			for _, operation := range req.Operations {
				if operation.Type == "create_canvas" {
					return conflictReason(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("画布 %q 已存在，不能重复创建", canvasID))
				}
			}
		}
		if req.BaseRevision != nil && *req.BaseRevision > 0 && isCreate {
			return invalidCanvasBase("新画布不能使用已有版本作为基线")
		}

		now := time.Now().UTC().Format(time.RFC3339Nano)
		payload := map[string]json.RawMessage{}
		operations := req.Operations
		if isCreate {
			create := req.Operations[0]
			if strings.TrimSpace(create.ID) != "" && strings.TrimSpace(create.ID) != canvasID {
				return kernel.BadAuthRequest("画布创建操作的 ID 与请求路径不一致")
			}
			payload = map[string]json.RawMessage{
				"id":          jsonRawValue(canvasID),
				"nodes":       json.RawMessage(`[]`),
				"connections": json.RawMessage(`[]`),
			}
			for field, value := range create.Patch {
				if !allowedCanvasOperationField(field) {
					return kernel.BadAuthRequest(fmt.Sprintf("不支持的新画布字段: 字段 %q", field))
				}
				payload[field] = append(json.RawMessage(nil), value...)
			}
			operations = req.Operations[1:]
		} else {
			base, err := canvasProjectPayload(existing)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(base, &payload); err != nil {
				return err
			}
		}
		if err := applyCanvasOperations(payload, operations); err != nil {
			return err
		}
		delete(payload, "revision")
		delete(payload, "remoteContentHash")
		payload["id"] = jsonRawValue(canvasID)
		payload["updatedAt"] = jsonRawValue(now)
		if isCreate {
			payload["createdAt"] = jsonRawValue(now)
		} else {
			payload["createdAt"] = jsonRawValue(existing.CreatedAt)
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if !req.TrustedServerMutation {
			if containsInlineMediaDataURL(raw) {
				return kernel.BadAuthRequest("画布数据包含内嵌媒体，请先上传到资源存储")
			}
			if err := ValidateCanvasMediaAssetsTx(tx, ownerKey, raw); err != nil {
				return err
			}
		}
		project, err := canvasProjectFromRaw(ownerKey, raw)
		if err != nil {
			return err
		}
		if project.ID != canvasID {
			return kernel.BadAuthRequest("画布 ID 与请求路径不一致")
		}
		currentRev := int64(0)
		if !isCreate {
			currentRev = existing.Revision
			if currentRev < 1 {
				currentRev = 1
			}
			project.CreatedAt = existing.CreatedAt
		}
		if err := AdmitCanvasProjectSaveTx(tx, user.ID, project.ID, int64(len(project.ProjectData)), isCreate); err != nil {
			return err
		}
		if !isCreate {
			if err := checkCanvasEditLeases(tx, ownerKey, existing, &project, req.EditProofs); err != nil {
				return err
			}
		}
		if isCreate {
			project.Revision = 1
		} else {
			project.Revision = currentRev + 1
		}
		saved, err := repository.SaveUserCanvasProjectTx(tx, project, currentRev)
		if err != nil {
			return err
		}
		projectJSON, err := canvasProjectPayload(saved)
		if err != nil {
			return err
		}
		result = CanvasOperationsResult{
			Revision:   saved.Revision,
			MutationID: mutationID,
			Project:    projectJSON,
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		candidate.ResultJSON, candidate.Revision = string(encoded), saved.Revision
		return repository.FinalizeCanvasMutationReceiptTx(tx, candidate)
	})
	if errors.Is(err, repository.ErrCanvasRevisionConflict) {
		return CanvasOperationsResult{}, canvasConcurrentWrite("画布正在更新，将自动重放原请求")
	}
	if errors.Is(err, repository.ErrCanvasEditLease) {
		return CanvasOperationsResult{}, conflictReason(kernel.ReasonCanvasEditLeaseConflict, err.Error())
	}
	if err != nil {
		return CanvasOperationsResult{}, err
	}
	if !result.Replayed {
		CanvasRealtimeChanged(ownerKey, canvasID)
	}
	return result, nil
}

func canvasOperationsDigest(req CanvasOperationsRequest) string {
	req.EditProofs = nil
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func decodeCanvasOperationsReceipt(raw string, result *CanvasOperationsResult) error {
	if strings.TrimSpace(raw) == "" {
		return errors.New("canvas mutation receipt requires a committed result")
	}
	return json.Unmarshal([]byte(raw), result)
}
