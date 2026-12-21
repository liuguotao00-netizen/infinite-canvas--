package repository

import (
	"strings"

	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func (store *Store) ListStorageObjectReferences(objectID string) ([]storagedto.StorageObjectRef, error) {
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return nil, nil
	}
	db := store.DB()
	key := "resource:" + objectID
	like := "%" + key + "%"
	urlLike := "%/api/resources/" + objectID + "/%"
	idLike := "%\"" + objectID + "\"%"
	var refs []storagedto.StorageObjectRef

	var assets []usersdto.Asset
	if err := db.Select("id", "title", "payload", "cover_url").Where("payload LIKE ? OR cover_url LIKE ?", like, like).Limit(20).Find(&assets).Error; err != nil {
		return nil, err
	}
	for _, item := range assets {
		refs = append(refs, storagedto.StorageObjectRef{Kind: "素材", ID: item.ID, Title: item.Title})
	}
	var skills []usersdto.AgentSkill
	if err := db.Select("id", "name", "cover_storage_key").Where("cover_storage_key LIKE ?", like).Limit(20).Find(&skills).Error; err != nil {
		return nil, err
	}
	for _, item := range skills {
		refs = append(refs, storagedto.StorageObjectRef{Kind: "技能封面", ID: item.ID, Title: item.Name})
	}
	var configs []usersdto.UserConfig
	if err := db.Select("user_id", "image_history").
		Where("image_history LIKE ? OR image_history LIKE ? OR image_history LIKE ?", like, urlLike, idLike).
		Limit(20).Find(&configs).Error; err != nil {
		return nil, err
	}
	for _, item := range configs {
		refs = append(refs, storagedto.StorageObjectRef{Kind: "生图历史", ID: item.UserID, Title: item.UserID})
	}
	return refs, nil
}
