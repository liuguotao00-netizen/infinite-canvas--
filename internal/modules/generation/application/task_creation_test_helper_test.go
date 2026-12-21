package application

import (
	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
)

// enqueueUnifiedGenerationTask 仅供同包单测构造任务并验证后续执行流程；
// 生产入口统一走 CreateTask 的事务路径，不保留生产兼容分支。
func (svc Service) enqueueUnifiedGenerationTask(in enqueueTaskInput) (*generationdto.Task, error) {
	var task *generationdto.Task
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		created, enqueueErr := svc.enqueueUnifiedGenerationTaskWithStore(tx, in)
		if enqueueErr != nil {
			return enqueueErr
		}
		task = created
		return nil
	})
	if err != nil {
		return nil, err
	}
	if svc.deps.Runtime.Wake != nil {
		svc.deps.Runtime.Wake()
	}
	return task, nil
}
