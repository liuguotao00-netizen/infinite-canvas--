package service

import (
	usersdto "mfncanvas/internal/modules/users/dto"

	gorm "gorm.io/gorm"

	usersrepository "mfncanvas/internal/modules/users/repository"

	kernel "mfncanvas/internal/platform/kernel"
	"time"
)

func ListAssets(store *gorm.DB, q kernel.Query) (usersdto.OfficialAssetList, error) {
	items, total, err := usersrepository.NewStore(store).ListAssets(q)
	if err != nil {
		return usersdto.OfficialAssetList{}, err
	}
	tags, categories, err := usersrepository.NewStore(store).ListAssetFilters(q)
	if err != nil {
		return usersdto.OfficialAssetList{}, err
	}
	return usersdto.OfficialAssetList{Items: items, Tags: tags, Categories: categories, Total: int(total)}, nil
}

func SaveAsset(store *gorm.DB, item usersdto.OfficialAsset) (usersdto.OfficialAsset, error) {
	now := time.Now().Format(time.RFC3339)
	if item.Type == "" {
		item.Type = usersdto.OfficialAssetTypeText
	}
	if item.ID == "" {
		item.ID = kernel.PrefixedID("asset")
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	if item.CoverURL == "" {
		item.CoverURL = OfficialAssetCoverURL(item)
	}
	return usersrepository.NewStore(store).SaveAsset(item)
}

func DeleteAsset(store *gorm.DB, id string) error {
	return usersrepository.NewStore(store).DeleteAsset(id)
}
