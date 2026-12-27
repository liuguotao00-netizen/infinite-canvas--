package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/modules/canvas/document"

	canvasdto "mfncanvas/internal/modules/canvas/dto"
	canvasmodel "mfncanvas/internal/modules/canvas/model"

	canvasrepo "mfncanvas/internal/modules/canvas/repository"

	canvasservice "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CanvasSyncStatus 当前 revision + 有效租约 + Agent 活动投影。
func (svc CanvasProjects) CanvasSyncStatus(ctx context.Context, canvasID string) (canvasservice.CanvasSyncStatusView, error) {
	store := svc.Store
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvasservice.CanvasSyncStatusView{}, err
	}
	canvasID = strings.TrimSpace(canvasID)
	project, found, err := canvasrepo.NewStore(store).WithContext(ctx).FindUserCanvasProjectMeta(ownerKey, canvasID)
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
	leases, err := canvasrepo.NewStore(store).WithContext(ctx).ListCanvasEditLeases(ownerKey, canvasID, now)
	if err != nil {
		return canvasservice.CanvasSyncStatusView{}, err
	}
	views := make([]canvasservice.CanvasEditLeaseView, 0, len(leases))
	for _, lease := range leases {
		views = append(views, canvasservice.CanvasEditLeaseView{
			NodeID: lease.NodeID, SessionID: lease.SessionID, ExpiresAt: lease.ExpiresAt.UTC().Format(time.RFC3339Nano),
		})
	}
	var agent *canvasservice.CanvasAgentActivityView
	if svc.AgentActivity != nil {
		activity, active, activityErr := svc.AgentActivity(ctx, ownerKey, canvasID)
		if activityErr != nil {
			return canvasservice.CanvasSyncStatusView{}, activityErr
		}
		if active {
			agent = &activity
		}
	}
	return canvasservice.CanvasSyncStatusView{
		Revision:   revision,
		Exists:     found,
		ServerTime: now.Format(time.RFC3339Nano),
		Leases:     views,
		Agent:      agent,
	}, nil
}

// ChangeCanvasEditLease 获取/续期/释放节点编辑租约。画布必须已存在；release/renew 必须凭据命中。
func (svc CanvasDocumentService) ChangeCanvasEditLease(ctx context.Context, canvasID string, req canvasservice.CanvasEditLeaseRequest) (canvasservice.CanvasEditLeaseResult, error) {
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
	}
	if canvasID == "" || proof.NodeID == "" || len(proof.NodeID) > 160 || proof.SessionID == "" || len(proof.SessionID) > 160 || len(proof.Token) > 80 {
		return canvasservice.CanvasEditLeaseResult{}, kernel.BadRequest("节点或浏览器标识无效")
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "acquire" && action != "renew" && action != "release" {
		return canvasservice.CanvasEditLeaseResult{}, kernel.BadRequest("编辑租约操作无效")
	}
	now := time.Now().UTC()
	db := store.WithContext(ctx)
	var lease *canvasmodel.CanvasEditLease
	leaseChanged := false
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
			return err
		}
		// 租约事务只以 Select("id") 校验画布存活并更新租约行，避免心跳空读数 MB project_data；
		// owner 锁已串行同账号的画布写入与删除，不再对 canvas_projects 执行无意义的 revision 空更新。
		found, findErr := canvasrepo.LiveCanvasProjectExistsTx(tx, ownerKey, canvasID)
		if findErr != nil {
			return findErr
		}
		if !found {
			return kernel.NotFound("画布不存在")
		}
		changed, changedVisible, changeErr := canvasrepo.ChangeCanvasEditLeaseTx(tx, ownerKey, canvasID, proof, action, uuid.NewString(), now)
		if changeErr != nil {
			return changeErr
		}
		lease = changed
		leaseChanged = changedVisible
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
		result.Lease = &canvasdto.CanvasEditLease{
			NodeID:    lease.NodeID,
			SessionID: lease.SessionID,
			ExpiresAt: lease.ExpiresAt,
		}
		result.Token = lease.Token
	} else {
		result.Released = true
	}
	// acquire/release/所有权变化立即通知；纯续期只按窗口合并通知，避免每 5 秒心跳放大为全房间轮询。
	if leaseChanged {
		svc.changed(ownerKey, canvasID)
	} else if lease != nil {
		svc.leaseRenewed(ownerKey, canvasID)
	}
	return result, nil
}

// ApplyCanvasOperations 整批 ops 应用到投影文档后一次落库。mutationId 先占回收据再 Finalize。
// 配额锁（WithQuota）在开启数据库事务前获取，事务内不反向等待进程内配额锁；广播只在最外层提交后触发。
func (projectsService CanvasDocumentService) ApplyCanvasOperations(ctx context.Context, canvasID string, req canvasservice.CanvasOperationsRequest) (canvasservice.CanvasOperationsResult, error) {
	ownerKey, err := projectsService.OwnerKey(ctx)
	if err != nil {
		return canvasservice.CanvasOperationsResult{}, err
	}
	return projectsService.applyCanvasOperations(ctx, ownerKey, canvasID, req, false, projectsService.Store.WithContext(ctx))
}

// ApplyCanvasOperationsInUnitTx 在调用方事务内应用画布操作（供生成事务占用节点）：
// 复用画布版本、编辑租约、资源校验与收据；调用方必须已在外层事务之前持有账号存储配额锁，
// 本入口不获取配额锁、不独立提交、不广播，外层回滚时一起撤销。
func (projectsService CanvasDocumentService) ApplyCanvasOperationsInUnitTx(tx *gorm.DB, ownerKey, canvasID string, req canvasservice.CanvasOperationsRequest) (canvasservice.CanvasOperationsResult, error) {
	if tx == nil || tx.Statement == nil || tx.Statement.ConnPool == nil {
		return canvasservice.CanvasOperationsResult{}, errors.New("画布占用必须在事务内")
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return canvasservice.CanvasOperationsResult{}, errors.New("画布占用必须在事务内")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" {
		return canvasservice.CanvasOperationsResult{}, kernel.BadRequest("缺少账号标识")
	}
	return projectsService.applyCanvasOperations(context.Background(), ownerKey, canvasID, req, true, tx)
}

func (projectsService CanvasDocumentService) applyCanvasOperations(ctx context.Context, ownerKey, canvasID string, req canvasservice.CanvasOperationsRequest, inUnitTx bool, db *gorm.DB) (canvasservice.CanvasOperationsResult, error) {
	if db == nil {
		return canvasservice.CanvasOperationsResult{}, errors.New("数据库连接未初始化")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	userID := ownerKey
	canvasID = strings.TrimSpace(canvasID)
	mutationID := strings.TrimSpace(req.MutationID)
	if canvasID == "" || len(canvasID) > 80 || mutationID == "" || len(mutationID) > 160 || len(req.Operations) == 0 || len(req.Operations) > 500 {
		return canvasservice.CanvasOperationsResult{}, kernel.BadRequest("画布操作请求 ID、操作内容或批次大小无效")
	}
	if req.BaseRevision < 0 || req.BaseRevision >= 9007199254740991 {
		return canvasservice.CanvasOperationsResult{}, kernel.BadRequest("画布基线版本无效")
	}
	if len(req.EditProofs) > 500 {
		return canvasservice.CanvasOperationsResult{}, kernel.BadRequest("画布编辑凭据数量超出限制")
	}
	for i := range req.EditProofs {
		proof := req.EditProofs[i]
		proof.NodeID = strings.TrimSpace(proof.NodeID)
		proof.SessionID = strings.TrimSpace(proof.SessionID)
		proof.Token = strings.TrimSpace(proof.Token)
		req.EditProofs[i] = proof
	}
	digest := canvasservice.CanvasOperationsDigest(req)
	var result canvasservice.CanvasOperationsResult
	runTx := func(tx *gorm.DB) error {
		if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
			return err
		}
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
			if len(result.Project) == 0 {
				if currentProject, foundCurrent, currentErr := canvasrepo.FindCanvasProjectTx(tx, ownerKey, canvasID); currentErr == nil && foundCurrent {
					if currentPayload, payloadErr := canvasservice.CanvasProjectPayload(currentProject); payloadErr == nil {
						result.Project = currentPayload
					}
				}
			}
			return nil
		}
		// 已提交回执优先于新租约/凭证与版本校验；只有新提交才校验凭证结构、写入权限和受保护内容租约。
		if err := validateCanvasEditProofs(req.EditProofs); err != nil {
			return err
		}
		if projectsService.RequireWritable != nil {
			if err := projectsService.RequireWritable(tx, userID); err != nil {
				return err
			}
		}

		existing, found, findErr := canvasrepo.FindCanvasProjectTx(tx, ownerKey, canvasID)
		if findErr != nil {
			return findErr
		}
		isCreate := !found
		if isCreate && req.Operations[0].Type != "create_canvas" {
			return kernel.NotFound("画布不存在或已删除")
		}
		if !isCreate {
			if req.BaseRevision <= 0 {
				return kernel.BadRequest("画布写入缺少基础版本 baseRevision")
			}
			// 叶子路径字段级并发合并（对齐影策）：不再因 BaseRevision != currentRevision 一刀切拒绝，
			// 在行锁保护下直接把操作基于 before/beforeValue 合并到服务端当前最新文档；
			// 不同节点或同节点不同字段自动合并成功并递增 Revision，仅同字段基线变化时返回 canvas_field_conflict。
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
		var beforeRaw json.RawMessage
		if !isCreate {
			beforeRaw = json.RawMessage(existing.ProjectData)
			// 自动温和剥离旧画布中因素材强删留下的持久化断链，并在原 assetId 已删除但底层 resource 仍属本人 ready 状态时
			// 自动重绑到同用户另一关联素材（或清除陈旧 assetId），确保修改其他节点时不被历史断链或 409 锁死；
			// 本次请求新引入或移动路径的无效资源绝不剥离或重绑，仍由下方 validateMediaTx 严格拒绝。
			raw, err = canvasservice.RepairPurgedCanvasMediaOnSave(tx, ownerKey, beforeRaw, raw, projectsService.ActiveAssets)
			if err != nil {
				return err
			}
		}
		// 所有画布写入（含服务端任务回写）都必须经过同一套媒体资源校验，
		// 禁止内嵌 data URL 或引用不存在的跨用户资源。
		if projectsService.ContainsInlineMedia(raw) {
			return kernel.BadRequest("画布数据包含内嵌媒体，请先上传到资源存储")
		}
		if err := projectsService.validateMediaTx(tx, ownerKey, beforeRaw, raw); err != nil {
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
		encoded, err := canvasservice.EncodeCanvasOperationsReceipt(canvasservice.CanvasMutationReceiptSummary{
			ID:         saved.ID,
			Title:      saved.Title,
			CreatedAt:  saved.CreatedAt,
			UpdatedAt:  saved.UpdatedAt,
			Revision:   saved.Revision,
			MutationID: mutationID,
		})
		if err != nil {
			return err
		}
		candidate.ResultJSON, candidate.Revision = encoded, saved.Revision
		return canvasrepo.FinalizeCanvasMutationReceiptTx(tx, candidate)
	}
	var err error
	if inUnitTx {
		err = runTx(db)
	} else {
		err = projectsService.withQuota(ownerKey, func() error {
			return db.Transaction(runTx)
		})
	}
	if errors.Is(err, canvasrepo.ErrCanvasRevisionConflict) {
		// 冲突响应必须带上服务端当前 revision，供客户端立即对齐后重放；复用传入 db 避免连接池逃逸。
		currentRevision := int64(1)
		if project, found, findErr := canvasrepo.NewStore(db).WithContext(ctx).FindUserCanvasProjectMeta(ownerKey, canvasID); findErr == nil && found && project.Revision > 0 {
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
	if !result.Replayed && !inUnitTx {
		projectsService.changed(ownerKey, canvasID)
	}
	return result, nil
}

func validateCanvasEditProofs(proofs []canvasmodel.CanvasEditProof) error {
	seen := make(map[string]bool, len(proofs))
	for _, proof := range proofs {
		if proof.NodeID == "" || len(proof.NodeID) > 160 || proof.SessionID == "" || len(proof.SessionID) > 160 || proof.Token == "" || len(proof.Token) > 80 || seen[proof.NodeID] {
			return kernel.BadRequest("画布编辑凭据无效或重复")
		}
		seen[proof.NodeID] = true
	}
	return nil
}
