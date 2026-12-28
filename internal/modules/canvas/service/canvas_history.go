package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasdto "mfncanvas/internal/modules/canvas/dto"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// CanvasSnapshotReasonAuto 表示常规保存触发的 5 分钟节流自动快照。
	CanvasSnapshotReasonAuto = "auto"
	// CanvasSnapshotReasonBeforeRestore 表示时空回滚前强制留存的当前状态备份。
	CanvasSnapshotReasonBeforeRestore = "before_restore"
	// CanvasSnapshotReasonBeforeResourceRepair 表示触发断链媒体修复前强制留存的备份。
	CanvasSnapshotReasonBeforeResourceRepair = "before_resource_repair"

	// DefaultCanvasSnapshotMinInterval 是自动快照的最小节流间隔。
	DefaultCanvasSnapshotMinInterval = 5 * time.Minute
	// DefaultCanvasSnapshotMaxKeep 是单张画布最多保留的历史快照条数。
	DefaultCanvasSnapshotMaxKeep = 20
	// maxCanvasHistoryIDLen 限制历史接口接收的 canvasID 与 snapshotID 长度上限（对齐物理列长与统一画布 ID 规范）。
	maxCanvasHistoryIDLen = 80
)

// CanvasHistoryRestoreDeps 定义整画布回滚所需的外层配额锁、写准入、活跃 Agent 守卫、内嵌媒体守卫、媒体校验与实时广播回调。
type CanvasHistoryRestoreDeps struct {
	WithQuota           func(userID string, fn func() error) error
	RequireWritable     func(tx *gorm.DB, userID string) error
	AgentBusy           func(tx *gorm.DB, ownerKey string, canvasIDs []string) (map[string]CanvasAgentActivityView, error)
	ContainsInlineMedia func(json.RawMessage) bool
	ActiveAssets        ActiveAssetsLoader
	AdmitSaveTx         func(tx *gorm.DB, userID string, projectID string, nextDataBytes int64, isNew bool) error
	ValidateMediaTx     func(tx *gorm.DB, ownerKey string, beforeRaw, nextRaw json.RawMessage) error
	OnChanged           func(ownerKey, canvasID string)
}

// CheckCanvasAgentBusyTx 在高影响画布写事务（历史回滚、语义撤销等，已持有 owner + canvas 行锁后）
// 统一校验指定画布是否存在活跃或待收尾的 Agent 活动；命中返回 409 canvas_agent_busy。
func CheckCanvasAgentBusyTx(
	tx *gorm.DB,
	ownerKey string,
	canvasID string,
	agentBusy func(tx *gorm.DB, ownerKey string, canvasIDs []string) (map[string]CanvasAgentActivityView, error),
) error {
	if agentBusy == nil {
		return nil
	}
	activity, err := agentBusy(tx, ownerKey, []string{canvasID})
	if err != nil {
		return err
	}
	if item, ok := activity[canvasID]; ok {
		return CanvasAgentBusyError(canvasID, item)
	}
	for id, item := range activity {
		return CanvasAgentBusyError(id, item)
	}
	return nil
}

// RecordCanvasSnapshotInTx 在画布更新事务内（已持有 LockCanvasOwnerTx 与画布行锁后）于覆盖写入前留存整画布快照。
// 普通写入按 5 分钟节流，高风险变更（before_restore / before_resource_repair）传 force=true 强制留存，
// 同事务自动裁剪超出 20 条的旧快照；快照表不计入用户前端可见的结构化存储配额。
func RecordCanvasSnapshotInTx(
	ctx context.Context,
	tx *gorm.DB,
	beforeProject canvasmodel.CanvasProject,
	reason string,
	force bool,
) (bool, error) {
	return recordCanvasSnapshotAtInTx(ctx, tx, beforeProject, reason, force, time.Now().UTC())
}

func recordCanvasSnapshotAtInTx(
	ctx context.Context,
	tx *gorm.DB,
	beforeProject canvasmodel.CanvasProject,
	reason string,
	force bool,
	now time.Time,
) (bool, error) {
	if tx == nil {
		return false, errors.New("canvas snapshot requires transaction")
	}
	ownerKey := strings.TrimSpace(beforeProject.OwnerKey)
	canvasID := strings.TrimSpace(beforeProject.ID)
	payload := strings.TrimSpace(beforeProject.ProjectData)
	if ownerKey == "" || canvasID == "" || payload == "" {
		return false, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	// 节流期内零反序列化直接跳过，避免大画布高频保存每次都整树解析 project_data。
	if !force && DefaultCanvasSnapshotMinInterval > 0 {
		throttled, err := canvasrepo.ShouldThrottleCanvasSnapshotTx(
			ctx, tx, ownerKey, canvasID, now.UTC(), DefaultCanvasSnapshotMinInterval,
		)
		if err != nil {
			return false, err
		}
		if throttled {
			return false, nil
		}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = CanvasSnapshotReasonAuto
	}
	// 优先读取已同步落库的标量列 Title/NodeCount，仅当两列同时未填充时才兜底解析 payload。
	title := strings.TrimSpace(beforeProject.Title)
	nodeCount := beforeProject.NodeCount
	if title == "" && nodeCount == 0 {
		extractedTitle, extractedCount, _ := ExtractCanvasProjectSummaryFields(payload)
		if extractedTitle != "" {
			title = extractedTitle
		}
		if extractedCount > 0 {
			nodeCount = extractedCount
		}
	}
	title = truncateCanvasRunes(title, 255)
	revision := beforeProject.Revision
	if revision < 1 {
		revision = 1
	}
	snapshot := canvasmodel.CanvasSnapshot{
		ID:           uuid.NewString(),
		OwnerKey:     ownerKey,
		CanvasID:     canvasID,
		Revision:     revision,
		Reason:       reason,
		Title:        title,
		NodeCount:    nodeCount,
		PayloadJSON:  payload,
		StorageBytes: int64(len(payload)),
		CreatedAt:    now.UTC(),
	}
	// 上方已完成节流检查，此处传入 force=true 避免底层重复执行一次 SELECT created_at。
	return canvasrepo.MaybeCreateCanvasSnapshotTx(
		ctx,
		tx,
		snapshot,
		DefaultCanvasSnapshotMinInterval,
		DefaultCanvasSnapshotMaxKeep,
		true,
	)
}

// ListCanvasHistory 查询指定画布的历史快照摘要列表（不含大字段 payloadJson）与当前版本号。
func ListCanvasHistory(
	ctx context.Context,
	store *gorm.DB,
	ownerKey string,
	canvasID string,
) (canvasdto.CanvasHistoryList, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	if ownerKey == "" || canvasID == "" || len(canvasID) > maxCanvasHistoryIDLen {
		return canvasdto.CanvasHistoryList{}, kernel.BadRequest("画布参数无效")
	}
	repo := canvasrepo.NewStore(store).WithContext(ctx)
	meta, found, err := repo.FindUserCanvasProjectMeta(ownerKey, canvasID)
	if err != nil {
		return canvasdto.CanvasHistoryList{}, err
	}
	if !found {
		return canvasdto.CanvasHistoryList{}, kernel.NotFound("画布不存在")
	}
	currentRev := meta.Revision
	if currentRev < 1 {
		currentRev = 1
	}
	rows, err := repo.ListCanvasSnapshots(ctx, ownerKey, canvasID, DefaultCanvasSnapshotMaxKeep)
	if err != nil {
		return canvasdto.CanvasHistoryList{}, err
	}
	items := make([]canvasdto.CanvasSnapshotSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, toCanvasSnapshotSummary(row))
	}
	return canvasdto.CanvasHistoryList{
		Snapshots:       items,
		CurrentRevision: currentRev,
	}, nil
}

// GetCanvasHistorySnapshot 读取单条整画布历史快照详情（含完整 payloadJson）。
func GetCanvasHistorySnapshot(
	ctx context.Context,
	store *gorm.DB,
	ownerKey string,
	canvasID string,
	snapshotID string,
) (canvasdto.CanvasSnapshotDetail, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	snapshotID = strings.TrimSpace(snapshotID)
	if ownerKey == "" || canvasID == "" || len(canvasID) > maxCanvasHistoryIDLen || snapshotID == "" || len(snapshotID) > maxCanvasHistoryIDLen {
		return canvasdto.CanvasSnapshotDetail{}, kernel.BadRequest("历史快照参数无效")
	}
	repo := canvasrepo.NewStore(store).WithContext(ctx)
	_, found, err := repo.FindUserCanvasProjectMeta(ownerKey, canvasID)
	if err != nil {
		return canvasdto.CanvasSnapshotDetail{}, err
	}
	if !found {
		return canvasdto.CanvasSnapshotDetail{}, kernel.NotFound("画布不存在")
	}
	row, snapFound, err := repo.GetCanvasSnapshot(ctx, ownerKey, canvasID, snapshotID)
	if err != nil {
		return canvasdto.CanvasSnapshotDetail{}, err
	}
	if !snapFound {
		return canvasdto.CanvasSnapshotDetail{}, kernel.NotFound("历史快照不存在")
	}
	return canvasdto.CanvasSnapshotDetail{
		CanvasSnapshotSummary: toCanvasSnapshotSummary(row),
		PayloadJSON:           row.PayloadJSON,
	}, nil
}

// RestoreCanvasHistory 将画布原子回滚到指定历史快照：
// 严格遵循统一锁序（WithQuota → 事务内 LockCanvasOwnerTx → canvas_projects → canvas_snapshots → resource_references）：
//  1. 校验画布存在、无活跃节点编辑租约且当前 revision == expectedRevision（不匹配返回 409 冲突）；
//  2. 强制留存回滚前的当前版本快照（reason="before_restore", force=true）；
//  3. 经过 RepairPurgedCanvasMediaOnSave 自动清理快照中已被强删的断链媒体，绝不复活已删资源；
//  4. 递增 revision 写回 canvas_projects 并同步刷新 resource_references，事务提交后广播多端刷新。
func RestoreCanvasHistory(
	ctx context.Context,
	store *gorm.DB,
	deps CanvasHistoryRestoreDeps,
	ownerKey string,
	actorUserID string,
	canvasID string,
	snapshotID string,
	expectedRevision int64,
) (CanvasOperationsResult, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	actorUserID = strings.TrimSpace(actorUserID)
	if actorUserID == "" {
		actorUserID = ownerKey
	}
	canvasID = strings.TrimSpace(canvasID)
	snapshotID = strings.TrimSpace(snapshotID)
	if ownerKey == "" || canvasID == "" || len(canvasID) > maxCanvasHistoryIDLen || snapshotID == "" || len(snapshotID) > maxCanvasHistoryIDLen {
		return CanvasOperationsResult{}, kernel.BadRequest("回滚参数无效")
	}
	if expectedRevision <= 0 {
		return CanvasOperationsResult{}, kernel.BadRequest("缺少画布基线版本 expectedRevision")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var result CanvasOperationsResult
	run := func() error {
		return store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			if err := canvasrepo.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if deps.RequireWritable != nil {
				if err := deps.RequireWritable(tx, actorUserID); err != nil {
					return err
				}
			}
			existing, found, err := canvasrepo.FindCanvasProjectTx(tx, ownerKey, canvasID)
			if err != nil {
				return err
			}
			if !found {
				return kernel.NotFound("画布不存在")
			}
			now := time.Now().UTC()
			leases, err := canvasrepo.ListCanvasEditLeasesTx(tx, ownerKey, canvasID, now)
			if err != nil {
				return err
			}
			if len(leases) > 0 {
				return ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "画布仍有节点正在编辑，请稍后再回滚")
			}
			if err := CheckCanvasAgentBusyTx(tx, ownerKey, canvasID, deps.AgentBusy); err != nil {
				return err
			}
			currentRev := existing.Revision
			if currentRev < 1 {
				currentRev = 1
			}
			if currentRev != expectedRevision {
				return CanvasConcurrentWrite("画布版本已变化，请刷新后重试回滚", currentRev)
			}
			snap, snapFound, err := canvasrepo.GetCanvasSnapshotTx(ctx, tx, ownerKey, canvasID, snapshotID)
			if err != nil {
				return err
			}
			if !snapFound {
				return kernel.NotFound("历史快照不存在")
			}
			if _, err := RecordCanvasSnapshotInTx(ctx, tx, existing, CanvasSnapshotReasonBeforeRestore, true); err != nil {
				return err
			}

			restoredRaw, err := normalizeRestoredSnapshotPayload(snap.PayloadJSON, canvasID, existing.CreatedAt, now.Format(time.RFC3339Nano))
			if err != nil {
				return err
			}
			repairedRaw, err := RepairPurgedCanvasMediaOnSave(tx, ownerKey, restoredRaw, restoredRaw, deps.ActiveAssets)
			if err != nil {
				return err
			}
			if deps.ContainsInlineMedia != nil && deps.ContainsInlineMedia(repairedRaw) {
				return kernel.BadRequest("画布数据包含内嵌媒体，请先上传到资源存储")
			}
			if deps.ValidateMediaTx != nil {
				if err := deps.ValidateMediaTx(tx, ownerKey, restoredRaw, repairedRaw); err != nil {
					return err
				}
			}
			project, err := CanvasProjectFromRaw(ownerKey, repairedRaw)
			if err != nil {
				return err
			}
			project.CreatedAt = existing.CreatedAt
			project.Revision = currentRev + 1
			if deps.AdmitSaveTx != nil {
				if err := deps.AdmitSaveTx(tx, actorUserID, project.ID, int64(len(project.ProjectData)), false); err != nil {
					return err
				}
			}
			saved, err := canvasrepo.SaveUserCanvasProjectTx(tx, project, currentRev)
			if err != nil {
				return err
			}
			projectJSON, err := CanvasProjectPayload(saved)
			if err != nil {
				return err
			}
			result = CanvasOperationsResult{
				Revision:  saved.Revision,
				CreatedAt: saved.CreatedAt,
				UpdatedAt: saved.UpdatedAt,
				Project:   projectJSON,
			}
			return nil
		})
	}

	var err error
	if deps.WithQuota != nil {
		err = deps.WithQuota(actorUserID, run)
	} else {
		err = run()
	}
	if errors.Is(err, canvasrepo.ErrCanvasRevisionConflict) {
		currentRevision := int64(1)
		if meta, found, findErr := canvasrepo.NewStore(store).WithContext(ctx).FindUserCanvasProjectMeta(ownerKey, canvasID); findErr == nil && found && meta.Revision > 0 {
			currentRevision = meta.Revision
		}
		return CanvasOperationsResult{}, CanvasConcurrentWrite("画布正在更新，请刷新后重试回滚", currentRevision)
	}
	if err != nil {
		return CanvasOperationsResult{}, err
	}
	if deps.OnChanged != nil {
		deps.OnChanged(ownerKey, canvasID)
	}
	return result, nil
}

func normalizeRestoredSnapshotPayload(rawJSON, canvasID, createdAt, updatedAt string) (json.RawMessage, error) {
	payload := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(rawJSON), &payload); err != nil {
		return nil, kernel.BadRequest("历史快照数据损坏，无法回滚")
	}
	delete(payload, "revision")
	delete(payload, "remoteContentHash")
	delete(payload, "pendingAgentRequest")
	delete(payload, "autoTitlePending")
	payload["id"] = document.JSONRawValue(canvasID)
	if strings.TrimSpace(createdAt) != "" {
		payload["createdAt"] = document.JSONRawValue(createdAt)
	} else if _, ok := payload["createdAt"]; !ok {
		payload["createdAt"] = document.JSONRawValue(updatedAt)
	}
	payload["updatedAt"] = document.JSONRawValue(updatedAt)
	if rawNodes, ok := payload["nodes"]; ok && len(rawNodes) > 0 {
		var nodes []map[string]any
		if err := json.Unmarshal(rawNodes, &nodes); err == nil {
			for _, node := range nodes {
				if meta, ok := node["metadata"].(map[string]any); ok && meta != nil {
					document.ResetClonedNodeRuntimeState(meta)
				}
			}
			if encodedNodes, err := json.Marshal(nodes); err == nil {
				payload["nodes"] = encodedNodes
			}
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(encoded), nil
}

func toCanvasSnapshotSummary(row canvasmodel.CanvasSnapshot) canvasdto.CanvasSnapshotSummary {
	return canvasdto.CanvasSnapshotSummary{
		ID:           row.ID,
		CanvasID:     row.CanvasID,
		Revision:     row.Revision,
		Reason:       row.Reason,
		Title:        row.Title,
		NodeCount:    row.NodeCount,
		StorageBytes: row.StorageBytes,
		CreatedAt:    row.CreatedAt.UTC(),
	}
}
