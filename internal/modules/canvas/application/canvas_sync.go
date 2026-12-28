package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasdto "mfncanvas/internal/modules/canvas/dto"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvasservice "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"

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
	result, _, err := projectsService.applyCanvasOperationsCore(ctx, ownerKey, canvasID, req, false, false, projectsService.Store.WithContext(ctx))
	return result, err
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
	ctx := tx.Statement.Context
	if ctx == nil {
		ctx = context.Background()
	}
	result, _, err := projectsService.applyCanvasOperationsCore(ctx, ownerKey, canvasID, req, true, false, tx)
	return result, err
}

func (projectsService CanvasDocumentService) applyCanvasOperationsCore(
	ctx context.Context,
	ownerKey, canvasID string,
	req canvasservice.CanvasOperationsRequest,
	inUnitTx bool,
	captureSnapshot bool,
	db *gorm.DB,
) (canvasservice.CanvasOperationsResult, CanvasSemanticSnapshotResult, error) {
	if db == nil {
		return canvasservice.CanvasOperationsResult{}, CanvasSemanticSnapshotResult{}, errors.New("数据库连接未初始化")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	userID := ownerKey
	canvasID = strings.TrimSpace(canvasID)
	mutationID := strings.TrimSpace(req.MutationID)
	if canvasID == "" || len(canvasID) > 80 || mutationID == "" || len(mutationID) > 160 || len(req.Operations) == 0 || len(req.Operations) > 500 {
		return canvasservice.CanvasOperationsResult{}, CanvasSemanticSnapshotResult{}, kernel.BadRequest("画布操作请求 ID、操作内容或批次大小无效")
	}
	if req.BaseRevision < 0 || req.BaseRevision >= 9007199254740991 {
		return canvasservice.CanvasOperationsResult{}, CanvasSemanticSnapshotResult{}, kernel.BadRequest("画布基线版本无效")
	}
	if len(req.EditProofs) > 500 {
		return canvasservice.CanvasOperationsResult{}, CanvasSemanticSnapshotResult{}, kernel.BadRequest("画布编辑凭据数量超出限制")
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
	var snapResult CanvasSemanticSnapshotResult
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
			if len(result.Project) == 0 || captureSnapshot {
				if currentProject, foundCurrent, currentErr := canvasrepo.FindCanvasProjectTx(tx, ownerKey, canvasID); currentErr == nil && foundCurrent {
					if result.CreatedAt == "" {
						result.CreatedAt = currentProject.CreatedAt
					}
					if result.UpdatedAt == "" {
						result.UpdatedAt = currentProject.UpdatedAt
					}
					if len(result.Project) == 0 {
						if currentPayload, payloadErr := canvasservice.CanvasProjectPayload(currentProject); payloadErr == nil {
							result.Project = currentPayload
						}
					}
					if captureSnapshot {
						var curDoc map[string]any
						if json.Unmarshal([]byte(currentProject.ProjectData), &curDoc) == nil && curDoc != nil {
							snapResult.AfterSnapshotHash = canvascap.SnapshotHash(curDoc)
						}
					}
				}
			}
			if captureSnapshot {
				snapResult.Revision = result.Revision
				snapResult.MutationID = result.MutationID
				snapResult.Replayed = true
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
				if err := document.ValidateFieldValue(field, value); err != nil {
					return err
				}
				trimmed := strings.TrimSpace(string(value))
				if field == "connectionStyle" && (trimmed == "" || trimmed == "null") {
					delete(payload, field)
					continue
				}
				payload[field] = append(json.RawMessage(nil), value...)
			}
			operations = req.Operations[1:]
		} else {
			// 直接浅层反序列化顶层 raw map 并以行元数据覆写权威顶层键，省去写路径 CanvasProjectPayload 流式重拼。
			if err := json.Unmarshal([]byte(existing.ProjectData), &payload); err != nil {
				return kernel.BadRequest("画布数据格式错误")
			}
			payload["id"] = document.JSONRawValue(existing.ID)
			payload["revision"] = document.JSONRawValue(existing.Revision)
			payload["createdAt"] = document.JSONRawValue(existing.CreatedAt)
			payload["updatedAt"] = document.JSONRawValue(existing.UpdatedAt)
		}
		applied, err := document.ApplyOperationsParsed(payload, operations)
		if err != nil {
			return err
		}
		delete(payload, "revision")
		delete(payload, "remoteContentHash")
		createdAt := now
		if !isCreate {
			createdAt = existing.CreatedAt
		}
		payload["id"] = document.JSONRawValue(canvasID)
		payload["updatedAt"] = document.JSONRawValue(now)
		payload["createdAt"] = document.JSONRawValue(createdAt)

		// 组装内存候选文档：直接复用已解析的 nodes/connections，仅解码其余轻量顶层字段，避免二次解码节点树。
		afterDoc, err := buildCanvasDocFromPayload(payload, applied.Nodes, applied.Connections)
		if err != nil {
			return err
		}

		// 按需懒加载 beforeDoc（仅在需要断链修复、租约比对、缺失 assetId 回溯或 Agent 语义快照时最多解析 1 次）。
		var cachedBeforeDoc map[string]any
		beforeDocLoaded := false
		loadBeforeDoc := func() (map[string]any, error) {
			if beforeDocLoaded {
				return cachedBeforeDoc, nil
			}
			beforeDocLoaded = true
			if isCreate {
				cachedBeforeDoc = map[string]any{"nodes": []any{}, "connections": []any{}}
				return cachedBeforeDoc, nil
			}
			var doc map[string]any
			if err := json.Unmarshal([]byte(existing.ProjectData), &doc); err != nil {
				return nil, err
			}
			if doc == nil {
				doc = map[string]any{}
			}
			cachedBeforeDoc = doc
			return cachedBeforeDoc, nil
		}

		repairedPurgedMedia := false
		var knownReady map[string]struct{}
		if !isCreate && mayContainResourceReference(existing.ProjectData) {
			beforeDoc, loadErr := loadBeforeDoc()
			if loadErr != nil {
				return fmt.Errorf("读取已保存画布资源引用失败: %w", loadErr)
			}
			// 自动温和剥离旧画布中因素材强删留下的持久化断链，并在原 assetId 已删除但底层 resource 仍属本人 ready 状态时
			// 自动重绑到同用户另一关联素材（或清除陈旧 assetId），确保修改其他节点时不被历史断链或 409 锁死；
			// 本次请求新引入或移动路径的无效资源绝不剥离或重绑，仍由下方 validateMediaDocTx 严格拒绝。
			var repairErr error
			afterDoc, repairedPurgedMedia, knownReady, repairErr = canvasservice.RepairPurgedCanvasMediaOnSaveDoc(
				tx, ownerKey, beforeDoc, afterDoc, projectsService.ActiveAssets,
			)
			if repairErr != nil {
				return repairErr
			}
		}

		var raw json.RawMessage
		afterNodes := applied.Nodes
		if repairedPurgedMedia {
			afterNodes = extractCanvasNodesFromDoc(afterDoc)
			raw, err = json.Marshal(afterDoc)
		} else {
			raw, err = json.Marshal(payload)
		}
		if err != nil {
			return err
		}

		// 所有画布写入（含服务端任务回写）都必须经过同一套媒体资源校验，
		// 禁止内嵌 data URL 或引用不存在的跨用户资源。
		if projectsService.ContainsInlineMedia(raw) {
			return kernel.BadRequest("画布数据包含内嵌媒体，请先上传到资源存储")
		}
		var beforeLoader func() (map[string]any, error)
		if !isCreate {
			beforeLoader = loadBeforeDoc
		}
		resourceIDs, err := projectsService.validateMediaDocTx(tx, ownerKey, beforeLoader, afterDoc, knownReady)
		if err != nil {
			return err
		}

		titleStr, _ := afterDoc["title"].(string)
		project, err := canvasservice.CanvasProjectFromParsed(ownerKey, canvasID, createdAt, now, titleStr, afterNodes, raw)
		if err != nil {
			return err
		}
		if project.ID != canvasID {
			return kernel.BadRequest("画布 ID 与请求路径不一致")
		}
		currentRev := int64(0)
		var oldDataBytes int64
		if !isCreate {
			currentRev = existing.Revision
			if currentRev < 1 {
				currentRev = 1
			}
			oldDataBytes = int64(len(existing.ProjectData))
			project.CreatedAt = existing.CreatedAt
		}
		if err := projectsService.admitSaveWithOldBytesTx(tx, userID, int64(len(project.ProjectData)), oldDataBytes, isCreate); err != nil {
			return err
		}
		if !isCreate {
			loadBeforeNodes := func() ([]map[string]any, error) {
				beforeDoc, loadErr := loadBeforeDoc()
				if loadErr != nil {
					return nil, loadErr
				}
				return extractCanvasNodesFromDoc(beforeDoc), nil
			}
			if err := canvasservice.CheckCanvasEditLeasesWithNodes(tx, ownerKey, canvasID, afterNodes, loadBeforeNodes, req.EditProofs); err != nil {
				return err
			}
		}
		if isCreate {
			project.Revision = 1
		} else {
			project.Revision = currentRev + 1
		}
		if !isCreate {
			snapReason := canvasservice.CanvasSnapshotReasonAuto
			snapForce := false
			if repairedPurgedMedia {
				snapReason = canvasservice.CanvasSnapshotReasonBeforeResourceRepair
				snapForce = true
			}
			if _, snapErr := canvasservice.RecordCanvasSnapshotInTx(ctx, tx, existing, snapReason, snapForce); snapErr != nil {
				return snapErr
			}
		}
		saved, err := canvasrepo.SaveUserCanvasProjectWithMetaTx(tx, project, currentRev, resourceIDs)
		if err != nil {
			return err
		}

		merged := !isCreate && req.BaseRevision != currentRev
		repaired := repairedPurgedMedia
		var projectJSON json.RawMessage
		if merged || repaired {
			projectJSON, err = canvasservice.CanvasProjectPayload(saved)
			if err != nil {
				return err
			}
		}
		result = canvasservice.CanvasOperationsResult{
			Revision:   saved.Revision,
			MutationID: mutationID,
			CreatedAt:  saved.CreatedAt,
			UpdatedAt:  saved.UpdatedAt,
			Merged:     merged,
			Repaired:   repaired,
			Project:    projectJSON,
		}
		if captureSnapshot {
			beforeDoc, loadErr := loadBeforeDoc()
			if loadErr != nil {
				return loadErr
			}
			snapResult, err = buildSemanticSnapshotResult(saved.Revision, mutationID, beforeDoc, afterDoc)
			if err != nil {
				return err
			}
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
		return canvasservice.CanvasOperationsResult{}, CanvasSemanticSnapshotResult{}, canvasservice.CanvasConcurrentWrite("画布正在更新，将自动重放原请求", currentRevision)
	}
	if errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		return canvasservice.CanvasOperationsResult{}, CanvasSemanticSnapshotResult{}, canvasservice.ConflictReason(kernel.ReasonCanvasEditLeaseConflict, err.Error())
	}
	if err != nil {
		return canvasservice.CanvasOperationsResult{}, CanvasSemanticSnapshotResult{}, err
	}
	if !result.Replayed && !inUnitTx {
		projectsService.changed(ownerKey, canvasID)
	}
	return result, snapResult, nil
}

func buildCanvasDocFromPayload(
	payload map[string]json.RawMessage,
	nodes []map[string]any,
	connections []map[string]any,
) (map[string]any, error) {
	doc := make(map[string]any, len(payload))
	for key, rawVal := range payload {
		switch key {
		case "nodes":
			doc["nodes"] = nodes
		case "connections":
			doc["connections"] = connections
		default:
			if len(rawVal) == 0 {
				continue
			}
			var decoded any
			if err := json.Unmarshal(rawVal, &decoded); err != nil {
				return nil, err
			}
			doc[key] = decoded
		}
	}
	if _, ok := doc["nodes"]; !ok {
		doc["nodes"] = nodes
	}
	if _, ok := doc["connections"]; !ok {
		doc["connections"] = connections
	}
	return doc, nil
}

func extractCanvasNodesFromDoc(doc map[string]any) []map[string]any {
	if doc == nil {
		return nil
	}
	switch raw := doc["nodes"].(type) {
	case []map[string]any:
		return raw
	case []any:
		out := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			if node, ok := item.(map[string]any); ok && node != nil {
				out = append(out, node)
			}
		}
		return out
	default:
		return nil
	}
}

// mayContainResourceReference 零分配保守预筛：若原文不含任何 ASCII 大小写变体的 "resource" 且不含 "\u" 转义，
// 则文档必不包含任何 resource: / /api/resources/ / resourceId 引用，可跳过旧文档整树解析。
func mayContainResourceReference(raw string) bool {
	if strings.Contains(raw, `\u`) {
		return true
	}
	return containsASCIIFold(raw, "resource")
}

func containsASCIIFold(haystack, needle string) bool {
	n := len(needle)
	if n == 0 || len(haystack) < n {
		return false
	}
	firstLower := needle[0]
	firstUpper := firstLower - ('a' - 'A')
	limit := len(haystack) - n
	for i := 0; i <= limit; i++ {
		c := haystack[i]
		if c != firstLower && c != firstUpper {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			hc := haystack[i+j]
			nc := needle[j]
			if hc != nc && hc != nc-('a'-'A') {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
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
