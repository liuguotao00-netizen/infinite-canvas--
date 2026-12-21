package application

import (
	kernel "mfncanvas/internal/platform/kernel"

	settingssvc "mfncanvas/internal/modules/settings/service"
	workflowssvc "mfncanvas/internal/modules/workflows/service"

	workflowsrepository "mfncanvas/internal/modules/workflows/repository"

	gorm "gorm.io/gorm"
)

// EnsureDefaultOfficialCreativeWorkflows 写入官方工作流种子（固定 ID，仅首次）。
func EnsureDefaultOfficialCreativeWorkflows(store *gorm.DB) error {
	initialized, err := settingssvc.Initialized(store, settingssvc.CreativeWorkflowsOfficialInitialized)
	if err != nil || initialized {
		return err
	}
	current := kernel.Now()
	items := workflowssvc.DefaultOfficialCreativeWorkflows(current)
	return store.Transaction(func(tx *gorm.DB) error {
		repo := workflowsrepository.NewStore(tx)
		for _, item := range items {
			if _, err := repo.SaveCreativeWorkflow(item); err != nil {
				return err
			}
		}
		return settingssvc.MarkInitialized(tx, settingssvc.CreativeWorkflowsOfficialInitialized, current)
	})
}
