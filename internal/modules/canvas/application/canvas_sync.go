package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/modules/canvas/document"

	canvasmodel "mfncanvas/internal/modules/canvas/model"

	canvasrepo "mfncanvas/internal/modules/canvas/repository"

	canvasservice "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CanvasSyncStatus 当前 revision + 有效租约。
func (svc CanvasProjects) CanvasSyncStatus(ctx context.Context, canvasID string) (canvasservice.CanvasSyncStatusView, error) {
	store := svc.Store
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvasservice.CanvasSyncStatusView{}, err
	}
	canvasID = strings.TrimSpace(canvasID)
	project, found, err := canvasrepo.NewStore(store).FindUserCanvasProject(ownerKey, canvasID)
	if err != nil {
		return canvasservice.CanvasSyncStatusView{}, err
	}
	revision := int64(1)
	if found {
		revision = project.Revision
		if revision < 1 {
			revision = 1
		}
	}
	now := time.Now().UTC()
	leases, err := canvasrepo.NewStore(store).ListCanvasEditLeases(ownerKey, canvasID, now)
	if err != nil {
		return canvasservice.CanvasSyncStatusView{}, err
	}
	if leases == nil {
		leases = []canvasmodel.CanvasEditLease{}
	}
	return canvasservice.CanvasSyncStatusView{
		Revision:   revision,
		Exists:     found && project.DeletedAt == "",
		ServerTime: now.Format(time.RFC3339Nano),
		Leases:     leases,
	}, nil
}

// ChangeCanvasEditLease 获取/续期/释放节点编辑租约。画布必须已存在；release/renew 必须凭据命中。
func (svc CanvasProjects) ChangeCanvasEditLease(ctx context.Context, canvasID string, req canvasservice.CanvasEditLeaseRequest) (canvasservice.CanvasEditLeaseResult, error) {
	store := svc.Store
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvasservice.CanvasEditLeaseResult{}, err
	}
	canvasID = strings.TrimSpace(canvasID)
	proof := canvasmodel.CanvasEditProof{
		NodeID:    strings.TrimSpace(req.NodeID),
		SessionID: strings.TrimSpace(req.SessionID),
		Token:     strings.TrimSpace(req.Token),
		Field:     strings.TrimSpace(req.Field),
	}
	if canvasID == "" || proof.NodeID == "" || len(proof.NodeID) > 160 || proof.SessionID == "" || len(proof.SessionID) > 160 || len(proof.Token) > 80 || len(proof.Field) > 160 {
		return canvasservice.CanvasEditLeaseResult{}, kernel.BadRequest("节点或浏览器标识无效")
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "acquire" && action != "renew" && action != "release" {
		return canvasservice.CanvasEditLeaseResult{}, kernel.BadRequest("编辑租约操作无效")
	}
	now := time.Now().UTC()
	db := store.WithContext(ctx)
	var lease *canvasmodel.CanvasEditLease
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := canvasrepo.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
			return err
		}
		var existing canvasmodel.CanvasProject
		findErr := tx.Where("owner_key = ? AND id = ? AND deleted_at = ''", ownerKey, canvasID).First(&existing).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			return kernel.NotFound("画布不存在")
		}
		if findErr != nil {
			return findErr
		}
		changed, changeErr := canvasrepo.ChangeCanvasEditLeaseTx(tx, ownerKey, canvasID, proof, action, uuid.NewString(), now)
		if changeErr != nil {
			return changeErr
		}
		lease = changed
		return nil
	})
	if errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		return canvasservice.CanvasEditLeaseResult{}, canvasservice.ConflictReason(kernel.ReasonCanvasEditLeaseConflict, err.Error())
	}
	if err != nil {
		return canvasservice.CanvasEditLeaseResult{}, err
	}
	result := canvasservice.CanvasEditLeaseResult{ServerTime: now.Format(time.RFC3339Nano)}
	if lease != nil {
		result.Lease = lease
		result.Token = lease.Token
	} else {
		result.Released = true
	}
	return result, nil
}

// ApplyCanvasOperations 整批 ops 应用到投影文档后一次落库。mutationId 先占回收据再 Finalize。
func (projectsService CanvasProjects) ApplyCanvasOperations(ctx context.Context, canvasID string, req canvasservice.CanvasOperationsRequest) (canvasservice.CanvasOperationsResult, error) {
	ownerKey, err := projectsService.OwnerKey(ctx)
	if err != nil {
		return canvasservice.CanvasOperationsResult{}, err
	}
	userID := ownerKey
	canvasID = strings.TrimSpace(canvasID)
	mutationID := strings.TrimSpace(req.MutationID)
	if canvasID == "" || len(canvasID) > 80 || mutationID == "" || len(mutationID) > 160 || len(req.Operations) == 0 || len(req.Operations) > 500 {
		return canvasservice.CanvasOperationsResult{}, kernel.BadRequest("画布操作请求 ID、操作内容或批次大小无效")
	}
	if len(req.EditProofs) > 500 {
		return canvasservice.CanvasOperationsResult{}, kernel.BadRequest("画布编辑凭据数量超出限制")
	}
	seenProofs := make(map[string]bool, len(req.EditProofs))
	for i := range req.EditProofs {
		proof := req.EditProofs[i]
		proof.NodeID = strings.TrimSpace(proof.NodeID)
		proof.SessionID = strings.TrimSpace(proof.SessionID)
		proof.Token = strings.TrimSpace(proof.Token)
		proof.Field = strings.TrimSpace(proof.Field)
		req.EditProofs[i] = proof
		if proof.NodeID == "" || len(proof.NodeID) > 160 || proof.SessionID == "" || len(proof.SessionID) > 160 || proof.Token == "" || len(proof.Token) > 80 || len(proof.Field) > 160 || seenProofs[proof.NodeID+"/"+proof.Field] {
			return canvasservice.CanvasOperationsResult{}, kernel.BadRequest("画布编辑凭据无效或重复")
		}
		seenProofs[proof.NodeID+"/"+proof.Field] = true
	}
	if err := projectsService.RequireWritable(userID); err != nil {
		return canvasservice.CanvasOperationsResult{}, err
	}
	digest := canvasservice.CanvasOperationsDigest(req)
	db := projectsService.Store.WithContext(ctx)
	var result canvasservice.CanvasOperationsResult
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := canvasrepo.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
			return err
		}
		candidate := canvasmodel.CanvasMutationReceipt{
			ID: uuid.NewString(), OwnerKey: ownerKey, CanvasID: canvasID, MutationID: mutationID,
			PayloadDigest: digest, CreatedAt: time.Now().UTC(),
		}
		created, err := canvasrepo.TryCreateCanvasMutationReceiptTx(tx, candidate)
		if err != nil {
			return err
		}
		if !created {
			receipt, foundReceipt, err := canvasrepo.FindCanvasMutationReceiptTx(tx, ownerKey, canvasID, mutationID)
			if err != nil {
				return err
			}
			if !foundReceipt {
				return errors.New("canvas mutation receipt was not finalized")
			}
			if receipt.PayloadDigest != digest {
				return canvasservice.ConflictReason(kernel.ReasonCanvasMutationIDReused, "同一画布请求 ID 对应的操作内容不一致")
			}
			if err := canvasservice.DecodeCanvasOperationsReceipt(receipt.ResultJSON, &result); err != nil {
				return err
			}
			result.Revision = receipt.Revision
			result.MutationID = mutationID
			result.Replayed = true
			return nil
		}

		var existing canvasmodel.CanvasProject
		findErr := tx.Where("owner_key = ? AND id = ?", ownerKey, canvasID).First(&existing).Error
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
					return canvasservice.ConflictReason(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("画布 %q 已存在，不能重复创建", canvasID))
				}
			}
		}

		now := time.Now().UTC().Format(time.RFC3339Nano)
		payload := map[string]json.RawMessage{}
		operations := req.Operations
		if isCreate {
			create := req.Operations[0]
			if strings.TrimSpace(create.ID) != "" && strings.TrimSpace(create.ID) != canvasID {
				return kernel.BadRequest("画布创建操作的 ID 与请求路径不一致")
			}
			payload = map[string]json.RawMessage{
				"id":          document.JSONRawValue(canvasID),
				"nodes":       json.RawMessage(`[]`),
				"connections": json.RawMessage(`[]`),
			}
			for field, value := range create.Patch {
				if !document.AllowedField(field) {
					return kernel.BadRequest(fmt.Sprintf("不支持的新画布字段: 字段 %q", field))
				}
				payload[field] = append(json.RawMessage(nil), value...)
			}
			operations = req.Operations[1:]
		} else {
			base, err := canvasservice.CanvasProjectPayload(existing)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(base, &payload); err != nil {
				return err
			}
		}
		if err := document.ApplyOperations(payload, operations); err != nil {
			return err
		}
		delete(payload, "revision")
		delete(payload, "remoteContentHash")
		payload["id"] = document.JSONRawValue(canvasID)
		payload["updatedAt"] = document.JSONRawValue(now)
		if isCreate {
			payload["createdAt"] = document.JSONRawValue(now)
		} else {
			payload["createdAt"] = document.JSONRawValue(existing.CreatedAt)
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		// 所有画布写入（含服务端任务回写）都必须经过同一套媒体资源校验，
		// 禁止内嵌 data URL 或引用不存在的跨用户资源。
		if projectsService.ContainsInlineMedia(raw) {
			return kernel.BadRequest("画布数据包含内嵌媒体，请先上传到资源存储")
		}
		if err := projectsService.validateMediaTx(tx, ownerKey, raw); err != nil {
			return err
		}
		project, err := canvasservice.CanvasProjectFromRaw(ownerKey, raw)
		if err != nil {
			return err
		}
		if project.ID != canvasID {
			return kernel.BadRequest("画布 ID 与请求路径不一致")
		}
		currentRev := int64(0)
		if !isCreate {
			currentRev = existing.Revision
			if currentRev < 1 {
				currentRev = 1
			}
			project.CreatedAt = existing.CreatedAt
		}
		if err := projectsService.admitSaveTx(tx, userID, project.ID, int64(len(project.ProjectData)), isCreate); err != nil {
			return err
		}
		if !isCreate {
			if err := canvasservice.CheckCanvasEditLeases(tx, ownerKey, existing, &project, req.EditProofs); err != nil {
				return err
			}
		}
		if isCreate {
			project.Revision = 1
		} else {
			project.Revision = currentRev + 1
		}
		saved, err := canvasrepo.SaveUserCanvasProjectTx(tx, project, currentRev)
		if err != nil {
			return err
		}
		projectJSON, err := canvasservice.CanvasProjectPayload(saved)
		if err != nil {
			return err
		}
		result = canvasservice.CanvasOperationsResult{
			Revision:   saved.Revision,
			MutationID: mutationID,
			Project:    projectJSON,
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		candidate.ResultJSON, candidate.Revision = string(encoded), saved.Revision
		return canvasrepo.FinalizeCanvasMutationReceiptTx(tx, candidate)
	})
	if errors.Is(err, canvasrepo.ErrCanvasRevisionConflict) {
		// 冲突响应必须带上服务端当前 revision，供客户端立即对齐后重放。
		currentRevision := int64(1)
		if project, found, findErr := canvasrepo.NewStore(projectsService.Store).FindUserCanvasProject(ownerKey, canvasID); findErr == nil && found && project.Revision > 0 {
			currentRevision = project.Revision
		}
		return canvasservice.CanvasOperationsResult{}, canvasservice.CanvasConcurrentWrite("画布正在更新，将自动重放原请求", currentRevision)
	}
	if errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		return canvasservice.CanvasOperationsResult{}, canvasservice.ConflictReason(kernel.ReasonCanvasEditLeaseConflict, err.Error())
	}
	if err != nil {
		return canvasservice.CanvasOperationsResult{}, err
	}
	if !result.Replayed {
		projectsService.changed(ownerKey, canvasID)
	}
	return result, nil
}
