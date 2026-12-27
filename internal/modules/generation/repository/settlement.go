package repository

import (
	gorm "gorm.io/gorm"
	clause "gorm.io/gorm/clause"

	"encoding/json"
	"errors"
	"fmt"
	generationmodel "mfncanvas/internal/modules/generation/model"
	"strings"
)

func (store *Store) VideoSeconds(taskID, userID string) (int64, error) {
	// 结算只读取任务输入，沿用调用方绑定的事务。
	var task generationmodel.Task
	err := store.DB().Select("id", "input_json").Where("id = ? AND user_id = ?", strings.TrimSpace(taskID), userID).First(&task).Error
	if err != nil {
		return 0, err
	}
	seconds := secondsFromTaskInput(task.InputJSON)
	if seconds <= 0 {
		return 0, errors.New("缺少视频秒数")
	}
	return seconds, nil
}

func secondsFromTaskInput(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload == nil {
		return 0
	}
	if exec, ok := payload["_exec"].(map[string]any); ok {
		if seconds := positiveInt64(exec["videoSeconds"]); seconds > 0 {
			return seconds
		}
	}
	if config, ok := payload["config"].(map[string]any); ok {
		if seconds := positiveInt64(config["videoSeconds"]); seconds > 0 {
			return seconds
		}
	}
	if seconds := positiveInt64(payload["videoSeconds"]); seconds > 0 {
		return seconds
	}
	return 0
}

func positiveInt64(value any) int64 {
	switch typed := value.(type) {
	case string:
		var seconds int64
		if _, err := fmt.Sscan(strings.TrimSpace(typed), &seconds); err != nil || seconds <= 0 {
			return 0
		}
		return seconds
	case float64:
		if typed <= 0 {
			return 0
		}
		return int64(typed)
	case int:
		if typed <= 0 {
			return 0
		}
		return int64(typed)
	case int64:
		if typed <= 0 {
			return 0
		}
		return typed
	default:
		return 0
	}
}

// FailedTaskIDs 返回可组合的只读标识投影；自动退款必须排除已交付/媒体恢复/结果保存失败/上游成功证据的任务。
// 当 undelivered=true 时，先按状态与未结算个人账单收窄候选集，再在 Go 侧复用 isTaskAutoRefundEligible 精确判定，
// 彻底消灭对大 JSON 列的 8 连前导 % NOT LIKE 全表扫描。
func FailedTaskIDs(db *gorm.DB, undelivered bool) *gorm.DB {
	if !undelivered {
		return db.Model(&generationmodel.Task{}).Select("id").Where("status IN ?", []string{"failed", "cancelled"})
	}
	var candidates []generationmodel.Task
	err := db.Model(&generationmodel.Task{}).
		Select("id", "status", "result_json", "media_recovery_json", "execution_diagnostic_json", "settlement_evidence_json").
		Where("status IN ?", []string{"failed", "cancelled"}).
		Where("(media_recovery_json = '' OR media_recovery_json IS NULL)").
		Where("EXISTS (SELECT 1 FROM billing_orders bo WHERE bo.task_id = tasks.id AND bo.status IN ('reserved', 'running') AND (bo.team_id = '' OR bo.team_id IS NULL))").
		Order("updated_at desc, id desc").
		Limit(2000).
		Find(&candidates).Error
	if err != nil {
		// 查询异常时 fail-closed 返回空集，绝不误放行退款。
		return db.Model(&generationmodel.Task{}).Select("id").Where("1 = 0")
	}
	eligibleIDs := make([]string, 0, len(candidates))
	for _, task := range candidates {
		if isTaskAutoRefundEligible(task) {
			eligibleIDs = append(eligibleIDs, task.ID)
		}
	}
	if len(eligibleIDs) == 0 {
		return db.Model(&generationmodel.Task{}).Select("id").Where("1 = 0")
	}
	return db.Model(&generationmodel.Task{}).Select("id").Where("id IN ?", eligibleIDs)
}

// isTaskAutoRefundEligible 是任务是否允许自动退款的唯一权威判定：
// 仅 failed/cancelled 且无已交付 URL、无媒体恢复检查点、无结果保存失败与上游成功/已受理/未知提交证据时返回 true。
func isTaskAutoRefundEligible(task generationmodel.Task) bool {
	if task.Status != "failed" && task.Status != "cancelled" {
		return false
	}
	if strings.Contains(strings.ToLower(task.ResultJSON), `"url"`) ||
		strings.TrimSpace(task.MediaRecoveryJSON) != "" ||
		strings.Contains(task.ExecutionDiagnosticJSON, "result_persistence_failed") {
		return false
	}
	evidence := strings.ToLower(task.SettlementEvidenceJSON)
	for _, marker := range []string{
		`"resultpersistencefailed":true`,
		`"upstreamsucceeded":true`,
		`"mediarecovery":true`,
		`"providersubmitted":true`,
		`"submissionoutcome":"unknown"`,
		`"submissionoutcome":"accepted"`,
	} {
		if strings.Contains(evidence, marker) {
			return false
		}
	}
	return true
}

// LockRefundTask 在原事务内先锁任务，再由计费锁账单，防止交付与退款并发。
func LockRefundTask(tx *gorm.DB, id, userID string) (bool, error) {
	var task generationmodel.Task
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select(
		"id", "status", "result_json", "media_recovery_json", "execution_diagnostic_json", "settlement_evidence_json",
	).Where("id = ? AND user_id = ?", id, userID).Take(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return isTaskAutoRefundEligible(task), nil
}
