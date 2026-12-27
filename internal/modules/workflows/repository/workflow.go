package repository

import (
	"errors"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"

	"gorm.io/gorm"
)

func (store *Store) ListPersonalCreativeWorkflows(userID string) ([]workflowsmodel.CreativeWorkflow, error) {
	db := store.DB()
	var err error
	var workflows []workflowsmodel.CreativeWorkflow
	// 个人创作工作流列表按 1000 条上限保护，避免无界加载。
	err = db.Where("catalog = ? AND owner_user_id = ?", workflowsmodel.WorkflowCatalogPersonal, userID).
		Order("updated_at DESC").Limit(1000).
		Find(&workflows).Error
	return workflows, err
}

func (store *Store) ListOfficialCreativeWorkflows() ([]workflowsmodel.CreativeWorkflow, error) {
	db := store.DB()
	var err error
	var workflows []workflowsmodel.CreativeWorkflow
	// 官方创作工作流列表上限 1000 条。
	err = db.Where("catalog = ?", workflowsmodel.WorkflowCatalogOfficial).
		Order("sort ASC, updated_at DESC").Limit(1000).
		Find(&workflows).Error
	return workflows, err
}

func (store *Store) ListCommunityCreativeWorkflows() ([]workflowsmodel.CreativeWorkflow, error) {
	db := store.DB()
	var err error
	var workflows []workflowsmodel.CreativeWorkflow
	// 社区工作流列表上限 1000 条。
	err = db.Where("catalog = ? AND enabled = ?", workflowsmodel.WorkflowCatalogCommunity, true).
		Order("updated_at DESC").Limit(1000).
		Find(&workflows).Error
	return workflows, err
}

func (store *Store) ListPendingCreativeWorkflowSubmissions() ([]workflowsmodel.CreativeWorkflow, error) {
	db := store.DB()
	var err error
	var workflows []workflowsmodel.CreativeWorkflow
	// 待审核提交列表上限 500 条。
	err = db.Where("catalog = ? AND publish_status = ?", workflowsmodel.WorkflowCatalogPersonal, workflowsmodel.WorkflowPublishPending).
		Order("submitted_at DESC, updated_at DESC").Limit(500).
		Find(&workflows).Error
	return workflows, err
}

func (store *Store) ListAdminCreativeWorkflows(catalog string) ([]workflowsmodel.CreativeWorkflow, error) {
	db := store.DB()
	var err error
	query := db.Order("sort ASC, updated_at DESC")
	switch catalog {
	case workflowsmodel.WorkflowCatalogOfficial:
		query = query.Where("catalog = ?", workflowsmodel.WorkflowCatalogOfficial)
	case workflowsmodel.WorkflowCatalogCommunity:
		query = query.Where("catalog = ?", workflowsmodel.WorkflowCatalogCommunity)
	case "pending":
		return store.ListPendingCreativeWorkflowSubmissions()
	default:
		query = query.Where("catalog IN ?", []string{workflowsmodel.WorkflowCatalogOfficial, workflowsmodel.WorkflowCatalogCommunity})
	}
	var workflows []workflowsmodel.CreativeWorkflow
	err = query.Limit(1000).Find(&workflows).Error
	return workflows, err
}

func (store *Store) GetCreativeWorkflow(id string) (workflowsmodel.CreativeWorkflow, bool, error) {
	db := store.DB()
	var err error
	var workflow workflowsmodel.CreativeWorkflow
	err = db.First(&workflow, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return workflowsmodel.CreativeWorkflow{}, false, nil
		}
		return workflowsmodel.CreativeWorkflow{}, false, err
	}
	return workflow, true, nil
}

func (store *Store) SaveCreativeWorkflow(workflow workflowsmodel.CreativeWorkflow) (workflowsmodel.CreativeWorkflow, error) {
	db := store.DB()
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&workflow).Error; err != nil {
			return err
		}
		ids := sharedassets.ExtractResourceIDsFromTexts(workflow.Data)
		return database.SyncResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerWorkflow, workflow.ID, workflow.OwnerUserID, ids, time.Now().UTC())
	})
	return workflow, err
}

func (store *Store) DeleteCreativeWorkflow(id string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&workflowsmodel.CreativeWorkflow{}, "id = ?", id).Error; err != nil {
			return err
		}
		return database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerWorkflow, id)
	})
}
