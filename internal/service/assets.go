package service

import (
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func ListAssets(q model.Query) (model.OfficialAssetList, error) {
	items, total, err := repository.ListAssets(q)
	if err != nil {
		return model.OfficialAssetList{}, err
	}
	tags, categories, err := repository.ListAssetFilters(q)
	if err != nil {
		return model.OfficialAssetList{}, err
	}
	return model.OfficialAssetList{Items: items, Tags: tags, Categories: categories, Total: int(total)}, nil
}

func SaveAsset(item model.OfficialAsset) (model.OfficialAsset, error) {
	now := time.Now().Format(time.RFC3339)
	if item.Type == "" {
		item.Type = model.OfficialAssetTypeText
	}
	if item.ID == "" {
		item.ID = newID("asset")
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	if item.CoverURL == "" {
		item.CoverURL = officialAssetCoverURL(item)
	}
	return repository.SaveAsset(item)
}

func DeleteAsset(id string) error {
	return repository.DeleteAsset(id)
}

func officialAssetCoverURL(item model.OfficialAsset) string {
	if item.CoverURL != "" {
		return item.CoverURL
	}
	if item.Type == model.OfficialAssetTypeImage {
		return item.URL
	}
	return ""
}
