package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"

	generationdto "mfncanvas/internal/modules/generation/dto"
)

func (store *Store) ListStorageObjectReferences(objectID string) ([]storagedto.StorageObjectRef, error) {
	db := store.DB()
	key := "resource:" + objectID
	like := "%" + key + "%"
	var refs []storagedto.StorageObjectRef

	var tasks []generationdto.Task
	if err := db.Select("id", "type", "prompt").Where("input_json LIKE ? OR result_json LIKE ? OR text_draft LIKE ?", like, like, like).Limit(20).Find(&tasks).Error; err != nil {
		return nil, err
	}
	for _, item := range tasks {
		title := item.Type
		if prompt := item.Prompt; prompt != "" {
			title = prompt
		}
		refs = append(refs, storagedto.StorageObjectRef{Kind: "生成任务", ID: item.ID, Title: title})
	}
	return refs, nil
}
