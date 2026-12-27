package application

import (
	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
)

// enqueueUnifiedGenerationTask 仅供同包单测构造任务并验证后续执行流程；
// 生产入口统一走 CreateTask 的事务路径，不保留生产兼容分支。
// 与生产路径一致：配额锁最外层 → 事务内任务准入（无锁预检）→ 写入任务。
func (svc Service) enqueueUnifiedGenerationTask(in enqueueTaskInput) (*generationdto.Task, error) {
	var task *generationdto.Task
	err := svc.withStorageQuota(in.Actor.ID, func() error {
		return svc.store.Transaction(func(tx *gorm.DB) error {
			if err := svc.admitMediaTaskCreateInTx(tx, in.Actor.ID, in.Req); err != nil {
				return err
			}
			created, enqueueErr := svc.enqueueUnifiedGenerationTaskWithStore(tx, in)
			if enqueueErr != nil {
				return enqueueErr
			}
			task = created
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if svc.deps.Runtime.Wake != nil {
		svc.deps.Runtime.Wake()
	}
	return task, nil
}
