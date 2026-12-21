package repository

import (
	"strings"

	storagedto "mfncanvas/internal/modules/storage/dto"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
)

// ListStorageObjectReferences 扫描创作工作流 data 中的资源引用。查询失败必须向上返回。
func (store *Store) ListStorageObjectReferences(objectID string) ([]storagedto.StorageObjectRef, error) {
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return nil, nil
	}
	db := store.DB()
	key := "resource:" + objectID
	var refs []storagedto.StorageObjectRef
	var workflows []workflowsmodel.CreativeWorkflow
	if err := db.Select("id", "name", "owner_user_id").
		Where("data LIKE ? OR data LIKE ? OR data LIKE ?", "%"+key+"%", "%/api/resources/"+objectID+"/%", "%\""+objectID+"\"%").
		Limit(20).Find(&workflows).Error; err != nil {
		return nil, err
	}
	for _, item := range workflows {
		title := item.Name
		if title == "" {
			title = item.OwnerUserID
		}
		refs = append(refs, storagedto.StorageObjectRef{Kind: "创作工作流", ID: item.ID, Title: title})
	}
	return refs, nil
}
