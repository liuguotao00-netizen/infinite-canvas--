package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
)

func (store *Store) ListStorageObjectReferences(objectID string) ([]storagedto.StorageObjectRef, error) {
	db := store.DB()
	key := "resource:" + objectID
	like := "%" + key + "%"
	var refs []storagedto.StorageObjectRef

	var projects []canvasmodel.CanvasProject
	if err := db.Select("id", "owner_key").Where("project_data LIKE ?", like).Limit(20).Find(&projects).Error; err != nil {
		return nil, err
	}
	for _, item := range projects {
		refs = append(refs, storagedto.StorageObjectRef{Kind: "画布项目", ID: item.ID, Title: item.OwnerKey})
	}
	return refs, nil
}
