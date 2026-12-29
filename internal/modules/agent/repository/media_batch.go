package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// CreateMediaBatchTx 在当前事务或独立事务内持久化批量并发媒体记录。
func (s *Store) CreateMediaBatchTx(ctx context.Context, row *agentmodel.MediaBatch) error {
	return withOptionalTransaction(ctx, s.db, func(tx *gorm.DB) error {
		if err := ensureConversationNotDeletedTx(ctx, tx, row.UserID, row.ProjectID, row.ConversationID); err != nil {
			return err
		}
		return tx.WithContext(ctx).Create(row).Error
	})
}

func (s *Store) GetMediaBatch(ctx context.Context, id string) (*agentmodel.MediaBatch, bool, error) {
	var row agentmodel.MediaBatch
	err := s.db.WithContext(ctx).Where("id = ?", strings.TrimSpace(id)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

func (s *Store) GetMediaBatchByApproval(ctx context.Context, approvalID string) (*agentmodel.MediaBatch, bool, error) {
	var row agentmodel.MediaBatch
	err := s.db.WithContext(ctx).Where("approval_id = ?", strings.TrimSpace(approvalID)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

func (s *Store) LatestMediaBatchByRun(ctx context.Context, runID string) (*agentmodel.MediaBatch, bool, error) {
	var row agentmodel.MediaBatch
	err := s.db.WithContext(ctx).
		Where("run_id = ?", strings.TrimSpace(runID)).
		Order("updated_at DESC, created_at DESC, id DESC").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

// HasActiveMediaBatchForRun 判断指定 Run 是否存在未终态的批量并发媒体任务，避免静默卡死守卫误杀正常推进中的批量生成。
func (s *Store) HasActiveMediaBatchForRun(ctx context.Context, runID string) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&agentmodel.MediaBatch{}).
		Where("run_id = ? AND phase IN ?", strings.TrimSpace(runID), []string{
			agentdto.MediaBatchPhaseApproval,
			agentdto.MediaBatchPhaseCanary,
			agentdto.MediaBatchPhaseCanaryDone,
			agentdto.MediaBatchPhaseRunning,
		}).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// ListActiveMediaBatches 返回仍处于 canary 或 running 阶段的批次，供 Recovery Worker 重启续接。
func (s *Store) ListActiveMediaBatches(ctx context.Context, limit int) ([]agentmodel.MediaBatch, error) {
	if limit <= 0 || limit > 200 {
		limit = 64
	}
	var rows []agentmodel.MediaBatch
	err := s.db.WithContext(ctx).
		Where("phase IN ?", []string{agentdto.MediaBatchPhaseCanary, agentdto.MediaBatchPhaseRunning}).
		Order("updated_at ASC, id ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// UpdateMediaBatchCAS 按 revision 乐观锁原子更新批次状态并递增 revision。
func (s *Store) UpdateMediaBatchCAS(ctx context.Context, id string, expectedRevision int64, updates map[string]any) (bool, error) {
	if updates == nil {
		updates = map[string]any{}
	}
	updates["revision"] = expectedRevision + 1
	if _, ok := updates["updated_at"]; !ok {
		updates["updated_at"] = time.Now().UTC()
	}
	res := s.db.WithContext(ctx).Model(&agentmodel.MediaBatch{}).
		Where("id = ? AND revision = ?", strings.TrimSpace(id), expectedRevision).
		Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// ClaimMediaBatchLease 以条件 UPDATE 抢占批量媒体调度租约，保证多实例集群对同一批次单赢家调度。
// 仅在无租约、本实例重入或前任租约已过期时抢占成功，不递增 revision 以免干扰业务状态 CAS。
func (s *Store) ClaimMediaBatchLease(ctx context.Context, batchID, owner string, ttl time.Duration, now time.Time) (bool, error) {
	batchID = strings.TrimSpace(batchID)
	owner = strings.TrimSpace(owner)
	if batchID == "" || owner == "" {
		return false, nil
	}
	if ttl <= 0 {
		ttl = 45 * time.Second
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	expiresAt := now.Add(ttl)
	res := s.db.WithContext(ctx).Model(&agentmodel.MediaBatch{}).
		Where("id = ? AND (lease_owner = '' OR lease_owner = ? OR lease_expires_at IS NULL OR lease_expires_at <= ?)", batchID, owner, now).
		Updates(map[string]any{
			"lease_owner":      owner,
			"lease_expires_at": expiresAt,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// RenewMediaBatchLease 续租当前实例持有的批量媒体调度租约；失租或已被他实例接管时返回 false。
func (s *Store) RenewMediaBatchLease(ctx context.Context, batchID, owner string, ttl time.Duration, now time.Time) (bool, error) {
	batchID = strings.TrimSpace(batchID)
	owner = strings.TrimSpace(owner)
	if batchID == "" || owner == "" {
		return false, nil
	}
	if ttl <= 0 {
		ttl = 45 * time.Second
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	expiresAt := now.Add(ttl)
	res := s.db.WithContext(ctx).Model(&agentmodel.MediaBatch{}).
		Where("id = ? AND lease_owner = ? AND lease_expires_at > ?", batchID, owner, now).
		Updates(map[string]any{
			"lease_expires_at": expiresAt,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}
