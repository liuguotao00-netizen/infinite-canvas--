package application

import (
	"context"
	"strings"

	canvasdto "mfncanvas/internal/modules/canvas/dto"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
)

// ListCanvasHistory 读取当前账号画布的历史快照摘要列表（最多 20 条，不含大文档正文）。
func (svc CanvasDocumentService) ListCanvasHistory(ctx context.Context, canvasID string) (canvasdto.CanvasHistoryList, error) {
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvasdto.CanvasHistoryList{}, err
	}
	return canvassvc.ListCanvasHistory(ctx, svc.Store, ownerKey, canvasID)
}

// GetCanvasHistorySnapshot 读取当前账号指定历史快照详情（含文档正文，供回滚前预览）。
func (svc CanvasDocumentService) GetCanvasHistorySnapshot(ctx context.Context, canvasID, snapshotID string) (canvasdto.CanvasSnapshotDetail, error) {
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvasdto.CanvasSnapshotDetail{}, err
	}
	return canvassvc.GetCanvasHistorySnapshot(ctx, svc.Store, ownerKey, canvasID, snapshotID)
}

// RestoreCanvasHistory 按 expectedRevision 乐观锁将画布回滚到指定历史快照：
// 复用 CanvasProjects 注入的 AgentBusy 守卫拦截活跃 Agent 冲突，回滚前自动强留前置快照。
func (svc CanvasProjects) RestoreCanvasHistory(
	ctx context.Context,
	canvasID string,
	snapshotID string,
	expectedRevision int64,
) (canvassvc.CanvasOperationsResult, error) {
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvassvc.CanvasOperationsResult{}, err
	}
	userID := strings.TrimSpace(ownerKey)
	deps := canvassvc.CanvasHistoryRestoreDeps{
		WithQuota:           svc.WithQuota,
		RequireWritable:     svc.RequireWritable,
		AgentBusy:           svc.AgentBusy,
		ContainsInlineMedia: svc.ContainsInlineMedia,
		ActiveAssets:        svc.ActiveAssets,
		AdmitSaveTx:         svc.admitSaveTx,
		ValidateMediaTx:     svc.validateMediaTx,
		OnChanged:           svc.changed,
	}
	return canvassvc.RestoreCanvasHistory(ctx, svc.Store, deps, ownerKey, userID, canvasID, snapshotID, expectedRevision)
}

// DuplicateCanvasProject 在当前账号内复制一张画布项目，生成新画布并共享同账号只读媒体引用。
func (svc CanvasDocumentService) DuplicateCanvasProject(ctx context.Context, sourceID, customTitle string) (canvassvc.CanvasProjectCloneSummary, error) {
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvassvc.CanvasProjectCloneSummary{}, err
	}
	userID := strings.TrimSpace(ownerKey)
	deps := canvassvc.CanvasDuplicateDeps{
		WithQuota:           svc.WithQuota,
		RequireWritable:     svc.RequireWritable,
		AdmitSaveTx:         svc.admitSaveTx,
		ContainsInlineMedia: svc.ContainsInlineMedia,
		ActiveAssets:        svc.ActiveAssets,
		OnChanged:           svc.changed,
	}
	return canvassvc.DuplicateCanvasProject(ctx, svc.Store, deps, ownerKey, userID, sourceID, customTitle)
}

// CloneSharedCanvasProject 按跨账号隔离规则将公开分享画布深克隆到当前登录账号（事务外流式拷贝媒体资源）。
func (svc CanvasDocumentService) CloneSharedCanvasProject(
	ctx context.Context,
	storageService *storagesvc.Service,
	shareToken string,
) (canvassvc.CanvasProjectCloneSummary, error) {
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvassvc.CanvasProjectCloneSummary{}, err
	}
	userID := strings.TrimSpace(ownerKey)
	deps := canvassvc.CanvasShareCloneDeps{
		CanvasDuplicateDeps: canvassvc.CanvasDuplicateDeps{
			WithQuota:           svc.WithQuota,
			RequireWritable:     svc.RequireWritable,
			AdmitSaveTx:         svc.admitSaveTx,
			ContainsInlineMedia: svc.ContainsInlineMedia,
			ActiveAssets:        svc.ActiveAssets,
			OnChanged:           svc.changed,
		},
		StorageService: storageService,
	}
	return canvassvc.CloneSharedCanvasProject(ctx, svc.Store, deps, ownerKey, userID, shareToken)
}
