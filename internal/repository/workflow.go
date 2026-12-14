package repository

import (
	"errors"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

func ListPersonalCreativeWorkflows(userID string) ([]model.CreativeWorkflow, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var workflows []model.CreativeWorkflow
	err = db.Where("catalog = ? AND owner_user_id = ?", model.WorkflowCatalogPersonal, userID).
		Order("updated_at DESC").
		Find(&workflows).Error
	return workflows, err
}

func ListOfficialCreativeWorkflows() ([]model.CreativeWorkflow, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var workflows []model.CreativeWorkflow
	err = db.Where("catalog = ?", model.WorkflowCatalogOfficial).
		Order("sort ASC, updated_at DESC").
		Find(&workflows).Error
	return workflows, err
}

func ListCommunityCreativeWorkflows() ([]model.CreativeWorkflow, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var workflows []model.CreativeWorkflow
	err = db.Where("catalog = ? AND enabled = ?", model.WorkflowCatalogCommunity, true).
		Order("updated_at DESC").
		Find(&workflows).Error
	return workflows, err
}

func ListPendingCreativeWorkflowSubmissions() ([]model.CreativeWorkflow, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var workflows []model.CreativeWorkflow
	err = db.Where("catalog = ? AND publish_status = ?", model.WorkflowCatalogPersonal, model.WorkflowPublishPending).
		Order("submitted_at DESC, updated_at DESC").
		Find(&workflows).Error
	return workflows, err
}

func ListAdminCreativeWorkflows(catalog string) ([]model.CreativeWorkflow, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	query := db.Order("sort ASC, updated_at DESC")
	switch catalog {
	case model.WorkflowCatalogOfficial:
		query = query.Where("catalog = ?", model.WorkflowCatalogOfficial)
	case model.WorkflowCatalogCommunity:
		query = query.Where("catalog = ?", model.WorkflowCatalogCommunity)
	case "pending":
		return ListPendingCreativeWorkflowSubmissions()
	default:
		query = query.Where("catalog IN ?", []string{model.WorkflowCatalogOfficial, model.WorkflowCatalogCommunity})
	}
	var workflows []model.CreativeWorkflow
	err = query.Find(&workflows).Error
	return workflows, err
}

func GetCreativeWorkflow(id string) (model.CreativeWorkflow, bool, error) {
	db, err := DB()
	if err != nil {
		return model.CreativeWorkflow{}, false, err
	}
	var workflow model.CreativeWorkflow
	err = db.First(&workflow, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.CreativeWorkflow{}, false, nil
		}
		return model.CreativeWorkflow{}, false, err
	}
	return workflow, true, nil
}

func SaveCreativeWorkflow(workflow model.CreativeWorkflow) (model.CreativeWorkflow, error) {
	db, err := DB()
	if err != nil {
		return workflow, err
	}
	return workflow, db.Save(&workflow).Error
}

func DeleteCreativeWorkflow(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.CreativeWorkflow{}, "id = ?", id).Error
}

func CreativeWorkflowsOfficialInitialized() (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	var count int64
	err = db.Model(&model.Setting{}).Where("key = ?", model.SettingKeyCreativeWorkflowsOfficialInitialized).Count(&count).Error
	return count > 0, err
}

func MarkCreativeWorkflowsOfficialInitialized(current string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	item := model.Setting{
		Key:       model.SettingKeyCreativeWorkflowsOfficialInitialized,
		Value:     []byte("true"),
		CreatedAt: current,
		UpdatedAt: current,
	}
	return db.Save(&item).Error
}

func InitializeOfficialCreativeWorkflows(items []model.CreativeWorkflow, current string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, item := range items {
			if err := tx.Save(&item).Error; err != nil {
				return err
			}
		}
		setting := model.Setting{
			Key:       model.SettingKeyCreativeWorkflowsOfficialInitialized,
			Value:     []byte("true"),
			CreatedAt: current,
			UpdatedAt: current,
		}
		return tx.Save(&setting).Error
	})
}