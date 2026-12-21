package repository

import (
	workflowsdto "mfncanvas/internal/modules/workflows/dto"

	"errors"
	"fmt"
	taskstate "mfncanvas/internal/shared/taskstate"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) SaveComfyBridgeRequest(request workflowsmodel.ComfyBridgeRequest, lockTaskStatus func(*gorm.DB, string) (string, error)) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if request.TaskID != "" {
			status, err := lockTaskStatus(tx, request.TaskID)
			if err != nil {
				return err
			}
			if status == string(taskstate.TaskStatusCancelled) {
				current := time.Now()
				request.Status, request.Error = "failed", "用户停止"
				request.CompletedAt, request.CleanupReadyAt = &current, &current
			}
		}
		var bridge workflowsmodel.ComfyBridge
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND owner_scope = ? AND owner_id = ? AND enabled = ?", request.BridgeID, request.OwnerScope, request.OwnerID, true).First(&bridge).Error; err != nil {
			return errors.New("Bridge 不存在或无权使用")
		}
		return tx.Create(&request).Error
	})
}

func (store *Store) GetComfyBridgeRequest(id string) (workflowsmodel.ComfyBridgeRequest, error) {
	db := store.DB()
	var err error
	var request workflowsmodel.ComfyBridgeRequest
	err = db.First(&request, "id = ?", id).Error
	return request, err
}

func (store *Store) DeleteComfyBridgeInspectRequest(id string) error {
	db := store.DB()
	return db.Where("id = ? AND kind = ?", id, "inspect_workflow").
		Delete(&workflowsmodel.ComfyBridgeRequest{}).Error
}

func (store *Store) GetComfyBridgeRequestByTaskID(taskID string) (workflowsmodel.ComfyBridgeRequest, bool, error) {
	db := store.DB()
	var err error
	var request workflowsmodel.ComfyBridgeRequest
	err = db.Where("task_id = ?", taskID).First(&request).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return workflowsmodel.ComfyBridgeRequest{}, false, nil
	}
	return request, err == nil, err
}

func (store *Store) ClaimComfyBridgeRequest(bridgeID, queue, leaseToken string, leaseExpiresAt time.Time) (*workflowsmodel.ComfyBridgeRequest, error) {
	db := store.DB()
	var err error
	var claimed *workflowsmodel.ComfyBridgeRequest
	err = db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var request workflowsmodel.ComfyBridgeRequest
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
			"bridge_id = ? AND expires_at > ? AND (status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)))",
			bridgeID,
			now,
			"pending",
			"claimed",
			now,
		)
		if queue == "inspect" {
			query = query.Where("kind = ?", "inspect_workflow")
		} else {
			query = query.Where("kind <> ?", "inspect_workflow")
		}
		if err := query.Order("created_at ASC").First(&request).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		update := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
			"id = ? AND expires_at > ? AND (status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)))",
			request.ID,
			now,
			"pending",
			"claimed",
			now,
		)
		if queue == "inspect" {
			update = update.Where("kind = ?", "inspect_workflow")
		} else {
			update = update.Where("kind <> ?", "inspect_workflow")
		}
		update = update.Updates(map[string]any{
			"status":           "claimed",
			"claimed_at":       now,
			"lease_token":      leaseToken,
			"lease_expires_at": leaseExpiresAt,
			"updated_at":       now,
		})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected == 1 {
			request.Status = "claimed"
			request.ClaimedAt = &now
			request.LeaseToken = leaseToken
			request.LeaseExpiresAt = &leaseExpiresAt
			claimed = &request
		}
		return nil
	})
	return claimed, err
}

func (store *Store) UpdateComfyBridgeLease(id, bridgeID, leaseToken string, leaseExpiresAt time.Time, checkpointJSON *string) (bool, error) {
	db := store.DB()
	now := time.Now()
	values := map[string]any{"lease_expires_at": leaseExpiresAt, "updated_at": now}
	if checkpointJSON != nil {
		values["checkpoint_json"] = *checkpointJSON
	}
	update := db.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
		"id = ? AND bridge_id = ? AND status = ? AND lease_token = ? AND expires_at > ?",
		id,
		bridgeID,
		"claimed",
		leaseToken,
		now,
	).Updates(values)
	return update.RowsAffected == 1, update.Error
}

func (store *Store) CompleteComfyBridgeRequest(id, bridgeID, leaseToken, status, result, failure string) (bool, error) {
	db := store.DB()
	var err error
	completed := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var request workflowsmodel.ComfyBridgeRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND bridge_id = ?", id, bridgeID).First(&request).Error; err != nil {
			return err
		}
		if request.LeaseToken == "" || request.LeaseToken != leaseToken {
			return workflowsdto.ErrComfyBridgeLeaseLost
		}
		switch request.Status {
		case "claimed":
			now := time.Now()
			if !request.ExpiresAt.After(now) {
				return fmt.Errorf("%w：请求已超时", workflowsdto.ErrComfyBridgeLeaseLost)
			}
			updates := map[string]any{
				"status":       status,
				"result_json":  result,
				"error":        failure,
				"completed_at": now,
				"updated_at":   now,
			}
			if request.Kind == "inspect_workflow" {
				updates["cleanup_ready_at"] = now
			}
			update := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
				"id = ? AND bridge_id = ? AND status = ? AND lease_token = ? AND expires_at > ?",
				id,
				bridgeID,
				"claimed",
				leaseToken,
				now,
			).Updates(updates)
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected != 1 {
				return workflowsdto.ErrComfyBridgeLeaseLost
			}
		case status:
			if request.ResultJSON != result || request.Error != failure {
				return fmt.Errorf("%w：重复回传的结果不一致", workflowsdto.ErrComfyBridgeLeaseLost)
			}
		default:
			return fmt.Errorf("%w：请求状态不允许回传", workflowsdto.ErrComfyBridgeLeaseLost)
		}
		completed = true
		return nil
	})
	return completed, err
}

func (store *Store) ConfirmComfyBridgeRequestCleanup(
	id, bridgeID, leaseToken string,
) (bool, error) {
	db := store.DB()
	var err error
	confirmed := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var request workflowsmodel.ComfyBridgeRequest
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND bridge_id = ?", id, bridgeID).
			First(&request).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			confirmed = true
			return nil
		}
		if err != nil {
			return err
		}
		if request.LeaseToken == "" || request.LeaseToken != leaseToken {
			return workflowsdto.ErrComfyBridgeLeaseLost
		}
		if request.Status != "succeeded" && request.Status != "failed" {
			return fmt.Errorf("%w：请求尚未完成", workflowsdto.ErrComfyBridgeLeaseLost)
		}
		if request.CleanupReadyAt == nil {
			now := time.Now()
			update := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
				Where(
					"id = ? AND bridge_id = ? AND lease_token = ? AND status IN ?",
					id,
					bridgeID,
					leaseToken,
					[]string{"succeeded", "failed"},
				).
				Updates(map[string]any{
					"cleanup_ready_at": now,
					"updated_at":       now,
				})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected != 1 {
				return workflowsdto.ErrComfyBridgeLeaseLost
			}
		}
		confirmed = true
		return nil
	})
	return confirmed, err
}

func (store *Store) MarkComfyBridgeRequestCleanupReadyByTaskID(
	taskID string,
) (bool, error) {
	db := store.DB()
	now := time.Now()
	update := db.Model(&workflowsmodel.ComfyBridgeRequest{}).
		Where(
			"task_id = ? AND status IN ? AND cleanup_ready_at IS NULL",
			taskID,
			[]string{"succeeded", "failed"},
		).
		Updates(map[string]any{
			"cleanup_ready_at": now,
			"updated_at":       now,
		})
	return update.RowsAffected > 0, update.Error
}

// ComfyBridgeRequestTaskIDs 返回已登记 Bridge 请求的 task_id 只读子查询，供 generation 预建补偿在同一连接上 NOT EXISTS 组合。
func ComfyBridgeRequestTaskIDs(db *gorm.DB) *gorm.DB {
	return db.Model(&workflowsmodel.ComfyBridgeRequest{}).Select("task_id").Where("task_id <> ''")
}

func (store *Store) CleanupComfyBridgeRequests(before, inspectBefore time.Time) error {
	db := store.DB()
	return db.Where(
		"status IN ? AND cleanup_ready_at IS NOT NULL AND ((kind = ? AND cleanup_ready_at <= ?) OR (kind <> ? AND cleanup_ready_at <= ?))",
		[]string{"succeeded", "failed"},
		"inspect_workflow",
		inspectBefore,
		"inspect_workflow",
		before,
	).Delete(&workflowsmodel.ComfyBridgeRequest{}).Error
}

func (store *Store) ExpireComfyBridgeRequests(bridgeID string) ([]string, bool, error) {
	db := store.DB()
	var err error
	var taskIDs []string
	hasActive := false
	err = db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var requests []workflowsmodel.ComfyBridgeRequest
		expired := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
			"status IN ? AND expires_at <= ?",
			[]string{"pending", "claimed"},
			now,
		)
		if bridgeID != "" {
			expired = expired.Where("bridge_id = ?", bridgeID)
		}
		if err := expired.Limit(200).Find(&requests).Error; err != nil {
			return err
		}
		if len(requests) > 0 {
			requestIDs := make([]string, 0, len(requests))
			inspectIDs := make([]string, 0)
			for _, request := range requests {
				requestIDs = append(requestIDs, request.ID)
				taskIDs = append(taskIDs, request.TaskID)
				if request.TaskID == "" {
					inspectIDs = append(inspectIDs, request.ID)
				}
			}
			if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).Where("id IN ? AND status IN ?", requestIDs, []string{"pending", "claimed"}).Updates(map[string]any{"status": "failed", "error": "Bridge 请求超时", "completed_at": now, "updated_at": now}).Error; err != nil {
				return err
			}
			if len(inspectIDs) > 0 {
				if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
					Where("id IN ?", inspectIDs).
					Updates(map[string]any{
						"cleanup_ready_at": now,
						"updated_at":       now,
					}).Error; err != nil {
					return err
				}
			}
		}
		active := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
			"status IN ?",
			[]string{"pending", "claimed"},
		)
		if bridgeID != "" {
			active = active.Where("bridge_id = ?", bridgeID)
		}
		var count int64
		if err := active.Count(&count).Error; err != nil {
			return err
		}
		hasActive = count > 0
		return nil
	})
	return taskIDs, hasActive, err
}
