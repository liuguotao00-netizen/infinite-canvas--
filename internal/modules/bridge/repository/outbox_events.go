package repository

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	bridgemodel "mfncanvas/internal/modules/bridge/model"
)

// CreateOutbox 插入一条下行 WSS 控制帧记录。
func (s *Store) CreateOutbox(row *bridgemodel.BridgeControlOutbox) error {
	return s.db.Create(row).Error
}

// PendingOutbox 按创建时间升序读取指定设备尚未确认的下行控制帧。
func (s *Store) PendingOutbox(deviceID string, limit int) ([]bridgemodel.BridgeControlOutbox, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var rows []bridgemodel.BridgeControlOutbox
	err := s.db.Where("device_id = ? AND acknowledged_at IS NULL", deviceID).
		Order("created_at ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// PendingOutboxDevices 查询当前存在未确认下行控制帧的设备 ID 列表。
func (s *Store) PendingOutboxDevices(limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var ids []string
	err := s.db.Model(&bridgemodel.BridgeControlOutbox{}).
		Distinct("device_id").
		Where("acknowledged_at IS NULL").
		Limit(limit).
		Pluck("device_id", &ids).Error
	return ids, err
}

// MarkOutboxDelivered 标记下行控制帧已通过 WSS 投递并递增尝试次数。
func (s *Store) MarkOutboxDelivered(id string, now time.Time) error {
	return s.db.Model(&bridgemodel.BridgeControlOutbox{}).Where("id = ?", id).Updates(map[string]any{
		"delivered_at": now,
		"attempts":     gorm.Expr("attempts + 1"),
	}).Error
}

// AckOutboxByID 按控制帧主键确认下行消息已被客户端消费。
func (s *Store) AckOutboxByID(id, deviceID string, now time.Time) error {
	return s.db.Model(&bridgemodel.BridgeControlOutbox{}).
		Where("id = ? AND device_id = ? AND acknowledged_at IS NULL", id, deviceID).
		Update("acknowledged_at", now).Error
}

// AckOutboxForAttempt 按设备、任务、尝试与可选消息类型批量确认已完成的下行控制帧。
func (s *Store) AckOutboxForAttempt(deviceID, jobID, attemptID, messageType string, now time.Time) error {
	q := s.db.Model(&bridgemodel.BridgeControlOutbox{}).
		Where("device_id = ? AND job_id = ? AND attempt_id = ? AND acknowledged_at IS NULL", deviceID, jobID, attemptID)
	if messageType != "" {
		q = q.Where("message_type = ?", messageType)
	}
	return q.Update("acknowledged_at", now).Error
}

// AppendJobEvent 在当前 Store（事务或连接）上对任务行加 FOR UPDATE 锁并按单调递增 sequence 追加审计事件。
func (s *Store) AppendJobEvent(jobID, userID, attemptID, eventType string, payload any, now time.Time) error {
	var job bridgemodel.BridgeJob
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "event_seq").
		First(&job, "id = ?", jobID).Error; err != nil {
		return err
	}
	seq := job.EventSeq + 1
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := s.db.Create(&bridgemodel.BridgeJobEvent{
		JobID:     jobID,
		Sequence:  seq,
		UserID:    userID,
		AttemptID: attemptID,
		EventType: eventType,
		EventJSON: string(raw),
		CreatedAt: now,
	}).Error; err != nil {
		return err
	}
	return s.db.Model(&bridgemodel.BridgeJob{}).Where("id = ?", jobID).Updates(map[string]any{
		"event_seq":  seq,
		"updated_at": now,
	}).Error
}

// JobEventsAfter 按递增 sequence 游标拉取任务的事件流。
func (s *Store) JobEventsAfter(userID, jobID string, after int64, limit int) ([]bridgemodel.BridgeJobEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var rows []bridgemodel.BridgeJobEvent
	err := s.db.Where("user_id = ? AND job_id = ? AND sequence > ?", userID, jobID, after).
		Order("sequence ASC").Limit(limit).Find(&rows).Error
	return rows, err
}
