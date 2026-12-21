package bootstrap

import (
	context "context"
	json "encoding/json"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	usershandler "mfncanvas/internal/modules/users/handler"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"

	gorm "gorm.io/gorm"
)

func bindUsersHTTP(store *gorm.DB, usersApp usersapp.Service) usershandler.Endpoints {
	return usershandler.Endpoints{
		UserFromContext: func(ctx context.Context) (usershandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		AssetsUseCases: usershandler.AssetsUseCases{
			ListAssets: func(q kernel.Query) (usershandler.OfficialAssetList, error) {
				result0, result1 := userssvc.ListAssets(store, q)
				return toUsersOfficialAssetList(result0), result1
			},
			SaveAsset: func(item usershandler.OfficialAsset) (usershandler.OfficialAsset, error) {
				result0, result1 := userssvc.SaveAsset(store, fromUsersOfficialAsset(item))
				return toUsersOfficialAsset(result0), result1
			},
			DeleteAsset: func(id string) error { return userssvc.DeleteAsset(store, id) },
		},
		UserAssetsUseCases: usershandler.UserAssetsUseCases{
			CurrentAssetsPage: func(actor usershandler.AuthUser, page int, pageSize int, filter usershandler.AssetPageFilter) (usershandler.AssetPage, error) {
				result0, result1 := userssvc.CurrentAssetsPage(store, actor, page, pageSize, usersdto.AssetPageFilter(filter))
				return usershandler.AssetPage(result0), result1
			},
			UpsertCurrentAssetJSON: func(actor usershandler.AuthUser, id string, raw json.RawMessage) (*usershandler.Asset, error) {
				result0, result1 := usersApp.UpsertCurrentAssetJSON(actor, id, raw)
				return projectPointer(result0, func(value usersdto.Asset) usershandler.Asset { return usershandler.Asset(value) }), result1
			},
			DeleteCurrentAssets: func(actor usershandler.AuthUser, ids []string) error {
				result0 := usersApp.DeleteCurrentAssets(actor, ids)
				return result0
			},
			CurrentAssetsByIDs: func(actor usershandler.AuthUser, ids []string) ([]json.RawMessage, error) {
				result0, result1 := userssvc.CurrentAssetsByIDs(store, actor, ids)
				return result0, result1
			},
			CurrentAssetFolders: func(actor usershandler.AuthUser) ([]usershandler.AssetFolder, error) {
				result0, result1 := userssvc.CurrentAssetFolders(store, actor)
				return projectSlice(result0, func(value usersdto.AssetFolder) usershandler.AssetFolder { return usershandler.AssetFolder(value) }), result1
			},
			CreateCurrentAssetFolder: func(actor usershandler.AuthUser, req userssvc.CreateUserAssetFolderRequest) (usershandler.AssetFolder, error) {
				result0, result1 := userssvc.CreateCurrentAssetFolder(store, actor, req)
				return usershandler.AssetFolder(result0), result1
			},
			UpdateCurrentAssetFolder: func(actor usershandler.AuthUser, folderID string, req userssvc.UpdateUserAssetFolderRequest) (usershandler.AssetFolder, error) {
				result0, result1 := userssvc.UpdateCurrentAssetFolder(store, actor, folderID, req)
				return usershandler.AssetFolder(result0), result1
			},
			DeleteCurrentAssetFolder: func(actor usershandler.AuthUser, folderID string) error {
				result0 := userssvc.DeleteCurrentAssetFolder(store, actor, folderID)
				return result0
			},
			MoveCurrentAssetsToFolder: func(actor usershandler.AuthUser, req userssvc.MoveUserAssetsRequest) error {
				result0 := userssvc.MoveCurrentAssetsToFolder(store, actor, req)
				return result0
			},
		},
		UserDataUseCases: usershandler.UserDataUseCases{
			CurrentUserConfig:          usersApp.CurrentUserConfig,
			SaveCurrentUserModelConfig: usersApp.SaveCurrentUserModelConfig,
			CurrentUserDataSnapshot:    usersApp.CurrentUserDataSnapshot,
		},
		UserGroupsUseCases: usershandler.UserGroupsUseCases{
			ListUserGroups: func(actor usershandler.AuthUser) (userssvc.UserGroupListView, error) {
				result0, result1 := usersApp.ListUserGroups(toUsersActor(actor))
				return result0, result1
			},
			CreateUserGroup: func(actor usershandler.AuthUser, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error) {
				result0, result1 := usersApp.CreateUserGroup(toUsersActor(actor), req)
				return result0, result1
			},
			UpdateUserGroup: func(actor usershandler.AuthUser, id string, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error) {
				result0, result1 := usersApp.UpdateUserGroup(toUsersActor(actor), id, req)
				return result0, result1
			},
			DeleteUserGroup: func(actor usershandler.AuthUser, id string) error {
				result0 := usersApp.DeleteUserGroup(toUsersActor(actor), id)
				return result0
			},
		},
	}
}

func toUsersActor(v usershandler.AuthUser) usersdto.Actor {
	return usersdto.Actor{ID: v.ID, Role: string(v.Role)}
}

func toUsersOfficialAssetList(v usersdto.OfficialAssetList) usershandler.OfficialAssetList {
	return usershandler.OfficialAssetList{
		Items:      projectSlice(v.Items, func(value usersdto.OfficialAsset) usershandler.OfficialAsset { return toUsersOfficialAsset(value) }),
		Tags:       v.Tags,
		Categories: v.Categories,
		Total:      v.Total,
	}
}

func toUsersOfficialAsset(v usersdto.OfficialAsset) usershandler.OfficialAsset {
	return usershandler.OfficialAsset{
		ID:          v.ID,
		Title:       v.Title,
		Type:        usershandler.OfficialAssetType(v.Type),
		CoverURL:    v.CoverURL,
		Tags:        v.Tags,
		Category:    v.Category,
		Description: v.Description,
		Content:     v.Content,
		URL:         v.URL,
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
}

func fromUsersOfficialAsset(v usershandler.OfficialAsset) usersdto.OfficialAsset {
	return usersdto.OfficialAsset{
		ID:          v.ID,
		Title:       v.Title,
		Type:        usersdto.OfficialAssetType(v.Type),
		CoverURL:    v.CoverURL,
		Tags:        v.Tags,
		Category:    v.Category,
		Description: v.Description,
		Content:     v.Content,
		URL:         v.URL,
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
}
