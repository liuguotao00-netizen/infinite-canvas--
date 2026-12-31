package repository

import (
	"time"

	"gorm.io/gorm/clause"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgemodel "mfncanvas/internal/modules/bridge/model"
)

// archtest:immutable 只读在途执行阶段集合，仅用于只读 WHERE IN 过滤。
var activeExecutionPhases = []string{
	bridgedto.PhaseOffered,
	bridgedto.PhasePrepared,
	bridgedto.PhaseAwaitingLocalElevation,
	bridgedto.PhaseStartAuthorized,
	bridgedto.PhaseStarting,
	bridgedto.PhaseSubmitted,
	bridgedto.PhaseRunning,
}

// archtest:immutable 只读所有未终结阶段集合（包含 queued），用于设备吊销同事务收敛。
var allInFlightPhases = []string{
	bridgedto.PhaseQueued,
	bridgedto.PhaseOffered,
	bridgedto.PhasePrepared,
	bridgedto.PhaseAwaitingLocalElevation,
	bridgedto.PhaseStartAuthorized,
	bridgedto.PhaseStarting,
	bridgedto.PhaseSubmitted,
	bridgedto.PhaseRunning,
}

// archtest:immutable 只读已获启动许可后的在途阶段集合，仅用于失联对账过滤。
var postPermitInFlightPhases = []string{
	bridgedto.PhaseStartAuthorized,
	bridgedto.PhaseStarting,
	bridgedto.PhaseSubmitted,
	bridgedto.PhaseRunning,
}

// JobForUser 按用户与任务 ID 查询本地任务。
func (s *Store) JobForUser(userID, jobID string) (*bridgemodel.BridgeJob, error) {
	var row bridgemodel.BridgeJob
	if err := s.db.First(&row, "id = ? AND user_id = ?", jobID, userID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// JobByID 按主键查询本地任务。
func (s *Store) JobByID(jobID string) (*bridgemodel.BridgeJob, error) {
	var row bridgemodel.BridgeJob
	if err := s.db.First(&row, "id = ?", jobID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// JobForDeviceSession 按任务 ID、设备 ID 与用户 ID 精确校验读取任务（防止跨设备伪造回执）。
func (s *Store) JobForDeviceSession(jobID, deviceID, userID string) (*bridgemodel.BridgeJob, error) {
	var row bridgemodel.BridgeJob
	if err := s.db.First(&row, "id = ? AND device_id = ? AND user_id = ?", jobID, deviceID, userID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// JobByOperation 按 (user_id, operation_id) 查询既有任务以支持幂等建单。
func (s *Store) JobByOperation(userID, operationID string) (*bridgemodel.BridgeJob, error) {
	var row bridgemodel.BridgeJob
	if err := s.db.First(&row, "user_id = ? AND operation_id = ?", userID, operationID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// JobsForUser 分页/按设备过滤列出用户的本地任务（最新优先）。
func (s *Store) JobsForUser(userID, deviceID string, limit int) ([]bridgemodel.BridgeJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := s.db.Where("user_id = ?", userID)
	if deviceID != "" {
		q = q.Where("device_id = ?", deviceID)
	}
	var rows []bridgemodel.BridgeJob
	err := q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// AttemptForJobDevice 按尝试 ID、任务 ID 与设备 ID 精确读取 Attempt。
func (s *Store) AttemptForJobDevice(attemptID, jobID, deviceID string) (*bridgemodel.BridgeJobAttempt, error) {
	var row bridgemodel.BridgeJobAttempt
	if err := s.db.First(&row, "id = ? AND job_id = ? AND device_id = ?", attemptID, jobID, deviceID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// CountActiveJobsForDevice 统计指定设备当前占用并发槽位的非排队在途任务数。
func (s *Store) CountActiveJobsForDevice(deviceID string) (int64, error) {
	var count int64
	err := s.db.Model(&bridgemodel.BridgeJob{}).
		Where("device_id = ? AND execution_phase IN ?", deviceID, activeExecutionPhases).
		Count(&count).Error
	return count, err
}

// QueuedDeviceIDs 查询存在排队中任务的设备 ID 集合。
func (s *Store) QueuedDeviceIDs(limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var ids []string
	err := s.db.Model(&bridgemodel.BridgeJob{}).
		Distinct("device_id").
		Where("execution_phase = ?", bridgedto.PhaseQueued).
		Limit(limit).
		Pluck("device_id", &ids).Error
	return ids, err
}

// QueuedJobsForDevice 按先进先出顺序读取设备待出队派发的任务。
func (s *Store) QueuedJobsForDevice(deviceID string, limit int) ([]bridgemodel.BridgeJob, error) {
	if limit <= 0 {
		return nil, nil
	}
	var rows []bridgemodel.BridgeJob
	err := s.db.Where("device_id = ? AND execution_phase = ?", deviceID, bridgedto.PhaseQueued).
		Order("created_at ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// InFlightJobsForDeviceForUpdate 在事务内加行锁查询指定设备全部未终结任务，供设备吊销收敛。
func (s *Store) InFlightJobsForDeviceForUpdate(deviceID string) ([]bridgemodel.BridgeJob, error) {
	var rows []bridgemodel.BridgeJob
	err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("device_id = ? AND execution_phase IN ?", deviceID, allInFlightPhases).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// CreateJobRecordInTx 在调用方已开启的事务内写入任务、首次尝试、可选 Outbox 与初始事件。
func (s *Store) CreateJobRecordInTx(
	job *bridgemodel.BridgeJob,
	attempt *bridgemodel.BridgeJobAttempt,
	outbox *bridgemodel.BridgeControlOutbox,
	eventType string,
	eventPayload any,
) error {
	if err := s.db.Create(job).Error; err != nil {
		return err
	}
	if err := s.db.Create(attempt).Error; err != nil {
		return err
	}
	if outbox != nil {
		if err := s.db.Create(outbox).Error; err != nil {
			return err
		}
	}
	return s.AppendJobEvent(job.ID, job.UserID, attempt.ID, eventType, eventPayload, job.CreatedAt)
}

// UpdateJobFields 按主键更新任务字段。
func (s *Store) UpdateJobFields(jobID string, fields map[string]any) error {
	return s.db.Model(&bridgemodel.BridgeJob{}).Where("id = ?", jobID).Updates(fields).Error
}

// UpdateJobWherePhase 仅当任务当前处于 expectedPhase 时执行 CAS 条件更新，返回影响行数。
func (s *Store) UpdateJobWherePhase(jobID, expectedPhase string, fields map[string]any) (int64, error) {
	res := s.db.Model(&bridgemodel.BridgeJob{}).
		Where("id = ? AND execution_phase = ?", jobID, expectedPhase).
		Updates(fields)
	return res.RowsAffected, res.Error
}

// UpdateJobWhereReconcile 仅当任务当前处于 expectedReconcile 时执行 CAS 条件更新，返回影响行数。
func (s *Store) UpdateJobWhereReconcile(jobID, expectedReconcile string, fields map[string]any) (int64, error) {
	res := s.db.Model(&bridgemodel.BridgeJob{}).
		Where("id = ? AND reconcile_state = ?", jobID, expectedReconcile).
		Updates(fields)
	return res.RowsAffected, res.Error
}

// UpdateAttemptFields 按主键更新执行尝试字段。
func (s *Store) UpdateAttemptFields(attemptID string, fields map[string]any) error {
	if attemptID == "" {
		return nil
	}
	return s.db.Model(&bridgemodel.BridgeJobAttempt{}).Where("id = ?", attemptID).Updates(fields).Error
}

// ExpiredElevationJobs 查询本机提权等待已超时的任务（零副作用安全拒绝）。
func (s *Store) ExpiredElevationJobs(now time.Time, limit int) ([]bridgemodel.BridgeJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []bridgemodel.BridgeJob
	err := s.db.Where("execution_phase = ? AND elevation_expires_at IS NOT NULL AND elevation_expires_at <= ?",
		bridgedto.PhaseAwaitingLocalElevation, now).
		Limit(limit).Find(&rows).Error
	return rows, err
}

// ActiveAttemptsForDevice 查询设备上全部在途执行尝试（供断线重连 reconcile.snapshot 核对）。
func (s *Store) ActiveAttemptsForDevice(deviceID string) ([]bridgemodel.BridgeJobAttempt, error) {
	var rows []bridgemodel.BridgeJobAttempt
	err := s.db.Where("device_id = ? AND execution_phase IN ?", deviceID, activeExecutionPhases).
		Order("created_at DESC").Find(&rows).Error
	return rows, err
}

// StaleJobsForReconcile 查询已获得启动许可但设备失联超时的任务（推进至 reconciling，绝不自动重跑）。
func (s *Store) StaleJobsForReconcile(cutoff time.Time, limit int) ([]bridgemodel.BridgeJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []bridgemodel.BridgeJob
	err := s.db.Where("execution_phase IN ? AND reconcile_state = ? AND updated_at <= ?",
		postPermitInFlightPhases, bridgedto.ReconcileObserved, cutoff).
		Limit(limit).Find(&rows).Error
	return rows, err
}

// StaleReconcilingJobs 查询长期处于 reconciling 且设备持续失联的 post-permit 任务，供集群巡检自动升级为 outcome_unknown。
func (s *Store) StaleReconcilingJobs(cutoff time.Time, limit int) ([]bridgemodel.BridgeJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []bridgemodel.BridgeJob
	err := s.db.Where("execution_phase IN ? AND reconcile_state = ? AND updated_at <= ?",
		postPermitInFlightPhases, bridgedto.ReconcileReconciling, cutoff).
		Limit(limit).Find(&rows).Error
	return rows, err
}
