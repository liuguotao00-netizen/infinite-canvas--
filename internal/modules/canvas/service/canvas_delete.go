package service

import (
	"context"
	"sort"
	"strings"
	"time"

	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
	sharedassets "mfncanvas/internal/shared/assets"

	"gorm.io/gorm"
)

// DeleteCanvasProjectsClearingLeases 在单一事务内按 owner → 画布固定顺序加锁并立即物理硬删画布。
// 事务内严格按顺序执行：
//  1. 锁账号 owner 并按升序逐个锁目标画布、校验无活跃编辑租约（任一存在活跃租约立即拒绝整批）；
//  2. 执行 guard（复核无活跃 Agent 活动并级联清理画布关联 Agent 数据）；
//  3. 收集目标画布正文与全部媒体版本引用的候选存储资源 ID，物理删除编辑租约、分享、变更回执、
//     媒体版本（含其 resource_references）、版本号发号器与画布行（含其 resource_references）；
//  4. 若装配了 releaseResources，在同一事务内对所有已无其他引用的候选资源软删并投递物理删除 outbox，
//     实现立即释放配额且避免事务内外部 I/O；任一步失败整体回滚。
func DeleteCanvasProjectsClearingLeases(
	store *gorm.DB,
	ownerKey string,
	ids []string,
	guard func(tx *gorm.DB) error,
	releaseResources func(tx *gorm.DB, ownerKey string, resourceIDs []string) (storagesvc.ResourceReleaseResult, error),
) (bool, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	ordered := uniqueSortedCanvasIDs(ids)
	if len(ordered) == 0 {
		return false, nil
	}
	now := time.Now().UTC()
	releasedResources := false
	err := store.Transaction(func(tx *gorm.DB) error {
		if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
			return err
		}
		for _, canvasID := range ordered {
			if err := canvasrepo.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
				return err
			}
			leases, err := canvasrepo.ListCanvasEditLeasesTx(tx, ownerKey, canvasID, now)
			if err != nil {
				return err
			}
			if len(leases) > 0 {
				return ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "画布仍有节点正在编辑，请稍后再删除")
			}
		}
		if guard != nil {
			if err := guard(tx); err != nil {
				return err
			}
		}
		repo := canvasrepo.NewStore(tx)
		candidateSet := map[string]struct{}{}
		collect := func(texts ...string) {
			for _, id := range sharedassets.ExtractResourceIDsFromTexts(texts...) {
				candidateSet[id] = struct{}{}
			}
		}
		if err := canvasrepo.DeleteCanvasSnapshotsByCanvasIDsTx(txContext(tx), tx, ownerKey, ordered); err != nil {
			return err
		}
		for _, canvasID := range ordered {
			project, found, err := canvasrepo.FindCanvasProjectTx(tx, ownerKey, canvasID)
			if err != nil {
				return err
			}
			if found {
				collect(project.ProjectData)
			}
			versions, err := repo.ListCanvasMediaVersionsForCanvasTx(tx, ownerKey, canvasID)
			if err != nil {
				return err
			}
			for _, version := range versions {
				collect(
					version.MediaJSON,
					version.CandidatesJSON,
					version.GenerationJSON,
					version.InputSnapshotJSON,
					version.ReceiptJSON,
				)
			}
			if err := canvasrepo.DeleteCanvasEditLeasesForCanvasTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if err := canvasrepo.DeleteCanvasShareTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if err := canvasrepo.DeleteCanvasMutationReceiptsForCanvasTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if _, err := repo.DeleteCanvasMediaVersionsForCanvasTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if _, err := repo.DeleteCanvasMediaVersionCountersForCanvasTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if _, err := repo.DeleteCanvasProjectHardTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
		}
		if len(candidateSet) > 0 && releaseResources != nil {
			candidateIDs := make([]string, 0, len(candidateSet))
			for id := range candidateSet {
				candidateIDs = append(candidateIDs, id)
			}
			sort.Strings(candidateIDs)
			result, releaseErr := releaseResources(tx, ownerKey, candidateIDs)
			if releaseErr != nil {
				return releaseErr
			}
			if len(result.Deleted) > 0 {
				releasedResources = true
			}
		}
		return nil
	})
	return releasedResources, err
}

func uniqueSortedCanvasIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	ordered := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	return ordered
}

func txContext(tx *gorm.DB) context.Context {
	if tx != nil && tx.Statement != nil && tx.Statement.Context != nil {
		return tx.Statement.Context
	}
	return context.Background()
}
