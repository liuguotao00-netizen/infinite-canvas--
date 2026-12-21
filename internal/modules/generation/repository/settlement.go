package repository

import (
	gorm "gorm.io/gorm"
	clause "gorm.io/gorm/clause"

	"encoding/json"
	"errors"
	"fmt"
	generationdto "mfncanvas/internal/modules/generation/dto"
	"strings"
)

func (store *Store) VideoSeconds(taskID, userID string) (int64, error) {
	// 结算只读取任务输入，沿用调用方绑定的事务。
	var task generationdto.Task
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
func FailedTaskIDs(db *gorm.DB, undelivered bool) *gorm.DB {
	q := db.Model(&generationdto.Task{}).Select("id").Where("status IN ?", []string{"failed", "cancelled"})
	if undelivered {
		q = q.Where(`LOWER(COALESCE(result_json,'')) NOT LIKE ?`, `%"url"%`).
			Where("(media_recovery_json = '' OR media_recovery_json IS NULL)").
			Where(`COALESCE(settlement_evidence_json,'') NOT LIKE '%"resultPersistenceFailed":true%'`).
			Where(`COALESCE(settlement_evidence_json,'') NOT LIKE '%"upstreamSucceeded":true%'`).
			Where(`COALESCE(settlement_evidence_json,'') NOT LIKE '%"mediaRecovery":true%'`).
			Where(`COALESCE(settlement_evidence_json,'') NOT LIKE '%"providerSubmitted":true%'`).
			Where(`COALESCE(settlement_evidence_json,'') NOT LIKE '%"submissionOutcome":"unknown"%'`).
			Where(`COALESCE(settlement_evidence_json,'') NOT LIKE '%"submissionOutcome":"accepted"%'`).
			Where(`COALESCE(execution_diagnostic_json,'') NOT LIKE '%result_persistence_failed%'`)
	}
	return q
}

// LockRefundTask 在原事务内先锁任务，再由计费锁账单，防止交付与退款并发。
func LockRefundTask(tx *gorm.DB, id, userID string) (bool, error) {
	var task generationdto.Task
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select(
		"id", "status", "result_json", "media_recovery_json", "execution_diagnostic_json", "settlement_evidence_json",
	).Where("id = ? AND user_id = ?", id, userID).Take(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if task.Status != "failed" && task.Status != "cancelled" {
		return false, nil
	}
	if strings.Contains(strings.ToLower(task.ResultJSON), `"url"`) ||
		strings.TrimSpace(task.MediaRecoveryJSON) != "" ||
		strings.Contains(task.ExecutionDiagnosticJSON, "result_persistence_failed") {
		return false, nil
	}
	evidence := strings.ToLower(task.SettlementEvidenceJSON)
	for _, marker := range []string{`"resultpersistencefailed":true`, `"upstreamsucceeded":true`, `"mediarecovery":true`, `"providersubmitted":true`, `"submissionoutcome":"unknown"`, `"submissionoutcome":"accepted"`} {
		if strings.Contains(evidence, marker) {
			return false, nil
		}
	}
	return true, nil
}
