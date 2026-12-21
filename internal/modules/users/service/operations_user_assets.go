package service

import (
	"encoding/json"
	"errors"
	kernel "mfncanvas/internal/platform/kernel"

	usersdto "mfncanvas/internal/modules/users/dto"

	usersrepository "mfncanvas/internal/modules/users/repository"
	"strings"
	"time"

	"gorm.io/gorm"
)

func CurrentAssetsPage(store *gorm.DB, actor usersdto.AuthUser, page, pageSize int, filter usersdto.AssetPageFilter) (usersdto.AssetPage, error) {
	if actor.ID == "" {
		return usersdto.AssetPage{}, errors.New(kernel.MsgLoginRequired)
	}
	page, pageSize = NormalizeAssetPage(page, pageSize)
	items, total, err := usersrepository.NewStore(store).AssetsPage(actor.ID, page, pageSize, filter)
	if err != nil {
		return usersdto.AssetPage{}, err
	}
	rawAssets := make([]json.RawMessage, 0, len(items))
	for _, asset := range items {
		payload := ClientAssetListPayload(asset)
		if len(payload) == 0 {
			continue
		}
		rawAssets = append(rawAssets, payload)
	}
	kindRows, categoryRows, folderRows, err := usersrepository.NewStore(store).AssetFacets(actor.ID, filter.Status)
	if err != nil {
		return usersdto.AssetPage{}, err
	}
	return usersdto.AssetPage{
		Assets: rawAssets, KindCounts: AssetFacetMap(kindRows), CategoryCounts: AssetFacetMap(categoryRows), FolderCounts: AssetFacetMap(folderRows),
		Page: page, PageSize: pageSize, Total: total, HasMore: int64(page*pageSize) < total,
	}, nil
}

func CurrentAssetsByIDs(store *gorm.DB, actor usersdto.AuthUser, ids []string) ([]json.RawMessage, error) {
	if actor.ID == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	ids = UniqueNonemptyStrings(ids)
	if len(ids) == 0 {
		return nil, errors.New("请选择素材")
	}
	if len(ids) > 100 {
		return nil, errors.New("一次最多查询 100 个素材")
	}
	out := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		item, err := usersrepository.NewStore(store).GetAsset(actor.ID, id)
		if err != nil {
			continue
		}
		if payload := ClientAssetPayload(*item); len(payload) > 0 {
			out = append(out, payload)
		}
	}
	return out, nil
}

func CurrentAssetFolders(store *gorm.DB, actor usersdto.AuthUser) ([]usersdto.AssetFolder, error) {
	if actor.ID == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	return usersrepository.NewStore(store).AssetFolders(actor.ID)
}

func CreateCurrentAssetFolder(store *gorm.DB, actor usersdto.AuthUser, req CreateUserAssetFolderRequest) (usersdto.AssetFolder, error) {
	if actor.ID == "" {
		return usersdto.AssetFolder{}, errors.New(kernel.MsgLoginRequired)
	}
	name, nameKey, err := NormalizeAssetFolderName(req.Name)
	if err != nil {
		return usersdto.AssetFolder{}, err
	}
	exists, err := usersrepository.NewStore(store).AssetFolderNameExists(actor.ID, nameKey, "")
	if err != nil {
		return usersdto.AssetFolder{}, err
	}
	if exists {
		return usersdto.AssetFolder{}, errors.New("已存在同名素材分类")
	}
	position, err := usersrepository.NewStore(store).NextAssetFolderPosition(actor.ID)
	if err != nil {
		return usersdto.AssetFolder{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	folder := usersdto.AssetFolder{ID: kernel.PrefixedID("af"), UserID: actor.ID, Name: name, NameKey: nameKey, Position: position, CreatedAt: now, UpdatedAt: now}
	if err := usersrepository.NewStore(store).CreateAssetFolder(&folder); err != nil {
		return usersdto.AssetFolder{}, err
	}
	return folder, nil
}

func UpdateCurrentAssetFolder(store *gorm.DB, actor usersdto.AuthUser, folderID string, req UpdateUserAssetFolderRequest) (usersdto.AssetFolder, error) {
	if actor.ID == "" {
		return usersdto.AssetFolder{}, errors.New(kernel.MsgLoginRequired)
	}
	folder, err := usersrepository.NewStore(store).AssetFolderForUser(actor.ID, strings.TrimSpace(folderID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return usersdto.AssetFolder{}, errors.New("素材分类不存在")
		}
		return usersdto.AssetFolder{}, err
	}
	name, nameKey, err := NormalizeAssetFolderName(req.Name)
	if err != nil {
		return usersdto.AssetFolder{}, err
	}
	exists, err := usersrepository.NewStore(store).AssetFolderNameExists(actor.ID, nameKey, folder.ID)
	if err != nil {
		return usersdto.AssetFolder{}, err
	}
	if exists {
		return usersdto.AssetFolder{}, errors.New("已存在同名素材分类")
	}
	folder.Name = name
	folder.NameKey = nameKey
	folder.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := usersrepository.NewStore(store).UpdateAssetFolder(folder); err != nil {
		return usersdto.AssetFolder{}, err
	}
	return *folder, nil
}

func DeleteCurrentAssetFolder(store *gorm.DB, actor usersdto.AuthUser, folderID string) error {
	if actor.ID == "" {
		return errors.New(kernel.MsgLoginRequired)
	}
	err := usersrepository.NewStore(store).DeleteAssetFolder(actor.ID, strings.TrimSpace(folderID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.New("素材分类不存在")
	}
	return err
}

func MoveCurrentAssetsToFolder(store *gorm.DB, actor usersdto.AuthUser, req MoveUserAssetsRequest) error {
	if actor.ID == "" {
		return errors.New(kernel.MsgLoginRequired)
	}
	ids := UniqueNonemptyStrings(req.AssetIDs)
	if len(ids) == 0 {
		return errors.New("请选择要移动的素材")
	}
	if len(ids) > 200 {
		return errors.New("一次最多移动 200 个素材")
	}
	folderID := strings.TrimSpace(req.FolderID)
	if folderID != "" {
		if _, err := usersrepository.NewStore(store).AssetFolderForUser(actor.ID, folderID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("目标素材分类不存在")
			}
			return err
		}
	}
	if err := usersrepository.NewStore(store).MoveAssetsToFolder(actor.ID, ids, folderID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("部分素材不存在或不属于当前用户")
		}
		return err
	}
	return nil
}
