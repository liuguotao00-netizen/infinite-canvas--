package service

import (
	"errors"

	"gorm.io/gorm"

	"mfncanvas/internal/shared/taskreview"
)

// TaskSnapshotReader 是账单核对读取任务状态/证据的只读端口。
// 由 bootstrap 注入 generation 表所有者的有界投影，billing 不得反向导入 generation。
type TaskSnapshotReader interface {
	Get(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error)
	Lock(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error)
	Load(tx *gorm.DB, taskIDs []string) (map[string]taskreview.Snapshot, error)
}

func requireTaskSnapshots(snapshots TaskSnapshotReader) error {
	if snapshots == nil {
		return errors.New("账单核对缺少任务快照端口")
	}
	return nil
}
