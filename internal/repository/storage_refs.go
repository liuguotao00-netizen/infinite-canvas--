package repository

import (
	"mfncanvas/internal/model"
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
	key := "resource:" + objectID
	like := "%" + key + "%"
	var refs []StorageObjectRef

	var projects []model.CanvasProject
	if err := db.Select("id", "user_id").Where("project_data LIKE ?", like).Limit(20).Find(&projects).Error; err == nil {
		for _, item := range projects {
			refs = append(refs, StorageObjectRef{Kind: "画布项目", ID: item.ID, Title: item.UserID})
		}
	}
	var tasks []model.Task
	if err := db.Select("id", "type", "prompt").Where("input_json LIKE ? OR result_json LIKE ? OR text_draft LIKE ?", like, like, like).Limit(20).Find(&tasks).Error; err == nil {
		for _, item := range tasks {
			title := item.Type
			if prompt := item.Prompt; prompt != "" {
				title = prompt
			}
			refs = append(refs, StorageObjectRef{Kind: "生成任务", ID: item.ID, Title: title})
		}
	}
	var assets []model.Asset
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
	if logRefs, err := APICallLogResourceReferences("", []string{objectID}); err == nil {
		refs = append(refs, logRefs...)
	}
	return refs, nil
}
