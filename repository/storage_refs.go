package repository

import (
	"mfncanvas/model"
)

type StorageObjectRef struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title"`
}

func ListStorageObjectReferences(objectID string) ([]StorageObjectRef, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	key := "server:" + objectID
	like := "%" + key + "%"
	var refs []StorageObjectRef

	var projects []model.CanvasProject
	if err := db.Select("id", "user_id").Where("project_data LIKE ?", like).Limit(20).Find(&projects).Error; err == nil {
		for _, item := range projects {
			refs = append(refs, StorageObjectRef{Kind: "画布项目", ID: item.ID, Title: item.UserID})
		}
	}
	var imageTasks []model.CanvasImageTask
	if err := db.Select("id", "storage_key").Where("storage_key LIKE ?", like).Limit(20).Find(&imageTasks).Error; err == nil {
		for _, item := range imageTasks {
			refs = append(refs, StorageObjectRef{Kind: "画布图片任务", ID: item.ID, Title: item.StorageKey})
		}
	}
	var audioTasks []model.CanvasAudioTask
	if err := db.Select("id", "storage_key").Where("storage_key LIKE ?", like).Limit(20).Find(&audioTasks).Error; err == nil {
		for _, item := range audioTasks {
			refs = append(refs, StorageObjectRef{Kind: "画布音频任务", ID: item.ID, Title: item.StorageKey})
		}
	}
	var assets []model.UserAsset
	if err := db.Select("id", "title", "payload", "cover_url").Where("payload LIKE ? OR cover_url LIKE ?", like, like).Limit(20).Find(&assets).Error; err == nil {
		for _, item := range assets {
			refs = append(refs, StorageObjectRef{Kind: "素材", ID: item.ID, Title: item.Title})
		}
	}
	var skills []model.AgentSkill
	if err := db.Select("id", "name", "cover_storage_key").Where("cover_storage_key LIKE ?", like).Limit(20).Find(&skills).Error; err == nil {
		for _, item := range skills {
			refs = append(refs, StorageObjectRef{Kind: "技能封面", ID: item.ID, Title: item.Name})
		}
	}
	return refs, nil
}
