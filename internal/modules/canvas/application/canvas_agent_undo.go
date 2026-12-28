package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvasservice "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"

	"gorm.io/gorm"
)

// MaxCanvasSemanticSnapshotBytes 限制单步 Agent 可撤销前像语义快照的最大体积（1 MiB），
// 超限记录为不可撤销（BeforeSemanticOmitted=true）以避免放大数据库存储。
const MaxCanvasSemanticSnapshotBytes = 1 << 20

// CanvasSemanticSnapshotResult 承载 Agent 写画布后的版本信息与前后语义快照哈希及前像 JSON。
type CanvasSemanticSnapshotResult struct {
	Revision              int64
	MutationID            string
	Replayed              bool
	BeforeSnapshotHash    string
	AfterSnapshotHash     string
	BeforeSemanticJSON    string
	BeforeSemanticOmitted bool
}

// CanvasSemanticUndoResult 是 Agent 单步语义撤销成功后的返回投影。
type CanvasSemanticUndoResult struct {
	Revision            int64
	CurrentSnapshotHash string
	CreatedAt           string
	UpdatedAt           string
}

// ApplyCanvasOperationsWithSnapshot 在单次画布写事务内应用操作并直接复用已解析内存文档计算前后语义哈希与前像，
// 零额外整树反序列化，供 Agent 模块原子记录单步 CAS 撤销凭据。
func (projectsService CanvasDocumentService) ApplyCanvasOperationsWithSnapshot(
	ctx context.Context,
	userID string,
	projectID string,
	req canvasservice.CanvasOperationsRequest,
) (CanvasSemanticSnapshotResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ownerKey, err := projectsService.resolveOwnerKey(ctx, userID)
	if err != nil {
		return CanvasSemanticSnapshotResult{}, err
	}
	_, snap, err := projectsService.applyCanvasOperationsCore(
		ctx, ownerKey, projectID, req, false, true, projectsService.Store.WithContext(ctx),
	)
	return snap, err
}

// UndoCanvasSemanticSnapshot 按双哈希 CAS 将画布语义内容原子回滚到指定前像快照（唯一单源入口）：
//  1. 严格遵循统一锁序：最外层 WithQuota → 事务内 LockCanvasOwnerTx → LockCanvasMutation → RequireWritable → FindCanvasProjectTx；
//  2. 在同一 PG 写锁事务内拦截活跃节点编辑租约，并执行调用方可选传入的 checkBusyTx（如 Agent 活跃活动原子校验），消灭 TOCTOU；
//  3. 双重 CAS：校验当前库文档 SnapshotHash == expectedHash（失配返 409 canvas_snapshot_conflict），并验签 beforeSemanticJSON 哈希 == beforeHash；
//  4. 先深拷贝独立文档再合并语义字段（nodes/connections/title 等），完整保留最新 chatSessions/viewport/UI 面板字段，
//     并调用 document.ResetClonedNodeRuntimeState 清理节点运行态键；
//  5. 经过断链媒体修复（独立 beforeDoc 与 candidateDoc 零共享指针）、媒体归属校验、配额准入与强制前置快照（before_restore）后递增 Revision 写回，事务提交后广播实时房间。
func (projectsService CanvasDocumentService) UndoCanvasSemanticSnapshot(
	ctx context.Context,
	userID string,
	projectID string,
	expectedHash string,
	beforeHash string,
	beforeSemanticJSON string,
	checkBusyTx func(tx *gorm.DB) error,
) (CanvasSemanticUndoResult, error) {
	if projectsService.Store == nil {
		return CanvasSemanticUndoResult{}, errors.New("数据库连接未初始化")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ownerKey, err := projectsService.resolveOwnerKey(ctx, userID)
	if err != nil {
		return CanvasSemanticUndoResult{}, err
	}
	projectID = strings.TrimSpace(projectID)
	expectedHash = strings.TrimSpace(expectedHash)
	beforeHash = strings.TrimSpace(beforeHash)
	if projectID == "" || len(projectID) > 80 {
		return CanvasSemanticUndoResult{}, kernel.BadRequest("画布标识无效")
	}
	if !canvascap.IsValidSnapshotHash(expectedHash) || !canvascap.IsValidSnapshotHash(beforeHash) {
		return CanvasSemanticUndoResult{}, kernel.BadRequest("画布快照哈希格式无效")
	}
	if strings.TrimSpace(beforeSemanticJSON) == "" {
		return CanvasSemanticUndoResult{}, kernel.BadRequest("缺少待恢复的画布语义快照")
	}
	var beforeSemanticDoc map[string]any
	if err := json.Unmarshal([]byte(beforeSemanticJSON), &beforeSemanticDoc); err != nil || beforeSemanticDoc == nil {
		return CanvasSemanticUndoResult{}, kernel.BadRequest("待恢复的画布语义快照格式损坏")
	}
	if canvascap.SnapshotHash(beforeSemanticDoc) != beforeHash {
		return CanvasSemanticUndoResult{}, kernel.BadRequest("待恢复的画布语义快照校验失败")
	}

	db := projectsService.Store.WithContext(ctx)
	var undoResult CanvasSemanticUndoResult
	err = projectsService.withQuota(ownerKey, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			if err := canvasrepo.LockCanvasMutation(tx, ownerKey, projectID); err != nil {
				return err
			}
			if projectsService.RequireWritable != nil {
				if err := projectsService.RequireWritable(tx, ownerKey); err != nil {
					return err
				}
			}
			existing, found, err := canvasrepo.FindCanvasProjectTx(tx, ownerKey, projectID)
			if err != nil {
				return err
			}
			if !found {
				return kernel.NotFound("画布不存在或已删除")
			}
			now := time.Now().UTC()
			leases, err := canvasrepo.ListCanvasEditLeasesTx(tx, ownerKey, projectID, now)
			if err != nil {
				return err
			}
			if len(leases) > 0 {
				return canvasservice.ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "画布仍有节点正在编辑，请稍后再撤销")
			}
			if checkBusyTx != nil {
				if err := checkBusyTx(tx); err != nil {
					return err
				}
			}
			var existingDoc map[string]any
			if err := json.Unmarshal([]byte(existing.ProjectData), &existingDoc); err != nil || existingDoc == nil {
				return kernel.BadRequest("画布数据格式错误")
			}
			currentHash := canvascap.SnapshotHash(existingDoc)
			if currentHash != expectedHash {
				return canvasservice.ConflictReason(canvasservice.ReasonCanvasSnapshotConflict, "画布已有后续变更，无法撤销此步骤")
			}

			// 先深拷贝独立 candidateDoc 再合并语义快照，避免原地修改 existingDoc 引发共享 map 污染；
			// 完整保留当前最新的 chatSessions/viewport/sidePanel/agentPanel 等非语义字段。
			candidateDoc := cloneCanvasJSONMap(existingDoc)
			if err := canvascap.MergeSemanticSnapshotIntoDoc(candidateDoc, json.RawMessage(beforeSemanticJSON)); err != nil {
				return kernel.BadRequest("合并画布语义快照失败")
			}
			nowStr := now.Format(time.RFC3339Nano)
			delete(candidateDoc, "revision")
			delete(candidateDoc, "remoteContentHash")
			candidateDoc["id"] = projectID
			createdAt := existing.CreatedAt
			if strings.TrimSpace(createdAt) == "" {
				createdAt = nowStr
			}
			candidateDoc["createdAt"] = createdAt
			candidateDoc["updatedAt"] = nowStr
			resetClonedRuntimeNodesInDoc(candidateDoc)

			// 构造独立 beforeRepairDoc 与 candidateDoc 完全解耦，防止 RepairPurgedCanvasMediaOnSaveDoc 原地修改污染 beforeDoc；
			// 允许温和剥离前像中已被强删的断链资源（与整画布历史回滚安全边界一致），绝不复活已删资源。
			beforeRepairDoc := cloneCanvasJSONMap(candidateDoc)
			finalDoc, _, knownReady, err := canvasservice.RepairPurgedCanvasMediaOnSaveDoc(
				tx, ownerKey, beforeRepairDoc, candidateDoc, projectsService.ActiveAssets,
			)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(finalDoc)
			if err != nil {
				return err
			}
			if projectsService.ContainsInlineMedia != nil && projectsService.ContainsInlineMedia(raw) {
				return kernel.BadRequest("画布数据包含内嵌媒体，请先上传到资源存储")
			}
			resourceIDs, err := projectsService.validateMediaDocTx(
				tx, ownerKey,
				func() (map[string]any, error) { return beforeRepairDoc, nil },
				finalDoc, knownReady,
			)
			if err != nil {
				return err
			}

			currentRev := existing.Revision
			if currentRev < 1 {
				currentRev = 1
			}
			titleStr, _ := finalDoc["title"].(string)
			finalNodes := extractCanvasNodesFromDoc(finalDoc)
			project, err := canvasservice.CanvasProjectFromParsed(ownerKey, projectID, createdAt, nowStr, titleStr, finalNodes, raw)
			if err != nil {
				return err
			}
			project.Revision = currentRev + 1
			if err := projectsService.admitSaveWithOldBytesTx(tx, ownerKey, int64(len(project.ProjectData)), int64(len(existing.ProjectData)), false); err != nil {
				return err
			}
			if _, err := canvasservice.RecordCanvasSnapshotInTx(ctx, tx, existing, canvasservice.CanvasSnapshotReasonBeforeRestore, true); err != nil {
				return err
			}
			saved, err := canvasrepo.SaveUserCanvasProjectWithMetaTx(tx, project, currentRev, resourceIDs)
			if err != nil {
				return err
			}
			undoResult = CanvasSemanticUndoResult{
				Revision:            saved.Revision,
				CurrentSnapshotHash: canvascap.SnapshotHash(finalDoc),
				CreatedAt:           saved.CreatedAt,
				UpdatedAt:           saved.UpdatedAt,
			}
			return nil
		})
	})
	if errors.Is(err, canvasrepo.ErrCanvasRevisionConflict) {
		currentRevision := int64(1)
		if meta, found, findErr := canvasrepo.NewStore(db).WithContext(ctx).FindUserCanvasProjectMeta(ownerKey, projectID); findErr == nil && found && meta.Revision > 0 {
			currentRevision = meta.Revision
		}
		return CanvasSemanticUndoResult{}, canvasservice.CanvasConcurrentWrite("画布正在更新，请刷新后重试撤销", currentRevision)
	}
	if errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		return CanvasSemanticUndoResult{}, canvasservice.ConflictReason(kernel.ReasonCanvasEditLeaseConflict, err.Error())
	}
	if err != nil {
		return CanvasSemanticUndoResult{}, err
	}
	projectsService.changed(ownerKey, projectID)
	return undoResult, nil
}

func (projectsService CanvasDocumentService) resolveOwnerKey(ctx context.Context, userID string) (string, error) {
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		return trimmed, nil
	}
	if projectsService.OwnerKey != nil {
		return projectsService.OwnerKey(ctx)
	}
	return "", kernel.BadRequest("缺少账号标识")
}

func buildSemanticSnapshotResult(revision int64, mutationID string, beforeDoc, afterDoc map[string]any) (CanvasSemanticSnapshotResult, error) {
	beforeHash := canvascap.SnapshotHash(beforeDoc)
	afterHash := canvascap.SnapshotHash(afterDoc)
	semanticRaw, err := canvascap.ExtractSemanticSnapshot(beforeDoc)
	if err != nil {
		return CanvasSemanticSnapshotResult{}, err
	}
	res := CanvasSemanticSnapshotResult{
		Revision:           revision,
		MutationID:         mutationID,
		BeforeSnapshotHash: beforeHash,
		AfterSnapshotHash:  afterHash,
	}
	if len(semanticRaw) > MaxCanvasSemanticSnapshotBytes {
		res.BeforeSemanticOmitted = true
	} else {
		res.BeforeSemanticJSON = string(semanticRaw)
	}
	return res, nil
}

func resetClonedRuntimeNodesInDoc(doc map[string]any) {
	for _, node := range extractCanvasNodesFromDoc(doc) {
		if meta, ok := node["metadata"].(map[string]any); ok && meta != nil {
			document.ResetClonedNodeRuntimeState(meta)
		}
	}
}

func cloneCanvasJSONMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = cloneCanvasJSONValue(v)
	}
	return out
}

func cloneCanvasJSONValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		return cloneCanvasJSONMap(item)
	case []any:
		out := make([]any, len(item))
		for i, child := range item {
			out[i] = cloneCanvasJSONValue(child)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(item))
		for i, child := range item {
			out[i] = cloneCanvasJSONMap(child)
		}
		return out
	default:
		return value
	}
}
