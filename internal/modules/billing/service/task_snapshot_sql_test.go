package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/internal/shared/taskreview"
)

// sqlTaskSnapshots 仅供 billing 单测读取 tasks 核对列；生产路径必须注入 generation 公开投影。
type sqlTaskSnapshots struct{}

func testTaskSnapshots() TaskSnapshotReader { return sqlTaskSnapshots{} }

func (sqlTaskSnapshots) Get(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return loadSQLTaskSnapshot(tx, taskID, false)
}

func (sqlTaskSnapshots) Lock(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return loadSQLTaskSnapshot(tx, taskID, true)
}

func (sqlTaskSnapshots) Load(tx *gorm.DB, taskIDs []string) (map[string]taskreview.Snapshot, error) {
	out := map[string]taskreview.Snapshot{}
	ids := make([]string, 0, len(taskIDs))
	seen := map[string]struct{}{}
	for _, raw := range taskIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if tx == nil || len(ids) == 0 {
		return out, nil
	}
	var rows []taskreview.Snapshot
	if err := tx.Table("tasks").
		Select("id, user_id, status, provider_request_id, settlement_evidence_json, billing_order_id, execution_kind, updated_at").
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}

func loadSQLTaskSnapshot(tx *gorm.DB, taskID string, lock bool) (*taskreview.Snapshot, error) {
	taskID = strings.TrimSpace(taskID)
	if tx == nil || taskID == "" {
		return nil, nil
	}
	query := tx.Table("tasks").Select("id, user_id, status, provider_request_id, settlement_evidence_json, billing_order_id, execution_kind, updated_at").Where("id = ?", taskID)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row taskreview.Snapshot
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

type failingTaskSnapshots struct{ err error }

func (f failingTaskSnapshots) Get(*gorm.DB, string) (*taskreview.Snapshot, error) {
	return nil, f.err
}
func (f failingTaskSnapshots) Lock(*gorm.DB, string) (*taskreview.Snapshot, error) {
	return nil, f.err
}
func (f failingTaskSnapshots) Load(*gorm.DB, []string) (map[string]taskreview.Snapshot, error) {
	return nil, f.err
}
