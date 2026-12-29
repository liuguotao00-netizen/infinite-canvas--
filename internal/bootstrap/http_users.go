package bootstrap

import (
	"context"
	json "encoding/json"

	gorm "gorm.io/gorm"

	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	usershandler "mfncanvas/internal/modules/users/handler"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func bindUsersHTTP(store *gorm.DB, usersApp usersapp.Service) usershandler.Endpoints {
	return usershandler.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		AssetsUseCases: usershandler.AssetsUseCases{
			ListAssets: func(q kernel.Query) (usersdto.OfficialAssetList, error) {
				return userssvc.ListAssets(store, q)
			},
			SaveAsset: func(item usersdto.OfficialAsset) (usersdto.OfficialAsset, error) {
				return userssvc.SaveAsset(store, item)
			},
			DeleteAsset: func(id string) error { return userssvc.DeleteAsset(store, id) },
		},
		UserAssetsUseCases: usershandler.UserAssetsUseCases{
			CurrentAssetsPage: func(actor usershandler.AuthUser, page int, pageSize int, filter usersdto.AssetPageFilter) (usersdto.AssetPage, error) {
				return userssvc.CurrentAssetsPage(store, actor, page, pageSize, filter)
			},
			UpsertCurrentAssetJSON: usersApp.UpsertCurrentAssetJSON,
			DeleteCurrentAssets:    usersApp.DeleteCurrentAssets,
			CurrentAssetsByIDs: func(actor usershandler.AuthUser, ids []string) ([]json.RawMessage, error) {
				return userssvc.CurrentAssetsByIDs(store, actor, ids)
			},
			CurrentAssetsByResourceKeys: usersApp.CurrentAssetsByResourceKeys,
			CurrentAssetFolders: func(actor usershandler.AuthUser) ([]usersdto.AssetFolder, error) {
				return userssvc.CurrentAssetFolders(store, actor)
			},
			CreateCurrentAssetFolder: func(actor usershandler.AuthUser, req userssvc.CreateUserAssetFolderRequest) (usersdto.AssetFolder, error) {
				return userssvc.CreateCurrentAssetFolder(store, actor, req)
			},
			UpdateCurrentAssetFolder: func(actor usershandler.AuthUser, folderID string, req userssvc.UpdateUserAssetFolderRequest) (usersdto.AssetFolder, error) {
				return userssvc.UpdateCurrentAssetFolder(store, actor, folderID, req)
			},
			DeleteCurrentAssetFolder: func(actor usershandler.AuthUser, folderID string) error {
				return userssvc.DeleteCurrentAssetFolder(store, actor, folderID)
			},
			MoveCurrentAssetsToFolder: func(actor usershandler.AuthUser, req userssvc.MoveUserAssetsRequest) error {
				return userssvc.MoveCurrentAssetsToFolder(store, actor, req)
			},
		},
		UserDataUseCases: usershandler.UserDataUseCases{
			CurrentUserConfig:          usersApp.CurrentUserConfig,
			SaveCurrentUserModelConfig: usersApp.SaveCurrentUserModelConfig,
			CurrentUserDataSnapshot:    usersApp.CurrentUserDataSnapshot,
		},
		UserGroupsUseCases: usershandler.UserGroupsUseCases{
			ListUserGroups:  usersApp.ListUserGroups,
			CreateUserGroup: usersApp.CreateUserGroup,
			UpdateUserGroup: usersApp.UpdateUserGroup,
			DeleteUserGroup: usersApp.DeleteUserGroup,
		},
		UserVoicesUseCases: usershandler.UserVoicesUseCases{
			ListUserVoices: func(ctx context.Context, actor usershandler.AuthUser) ([]usersdto.UserVoice, error) {
				return userssvc.ListCurrentUserVoices(ctx, store, actor)
			},
			CreateUserVoice: func(ctx context.Context, actor usershandler.AuthUser, req usersdto.CreateUserVoiceRequest) (usersdto.UserVoice, error) {
				return userssvc.CreateCurrentUserVoice(ctx, store, actor, req)
			},
			UpdateUserVoice: func(ctx context.Context, actor usershandler.AuthUser, id string, req usersdto.UpdateUserVoiceRequest) (usersdto.UserVoice, error) {
				return userssvc.UpdateCurrentUserVoice(ctx, store, actor, id, req)
			},
			DeleteUserVoice: func(ctx context.Context, actor usershandler.AuthUser, id string) error {
				return userssvc.DeleteCurrentUserVoice(ctx, store, actor, id)
			},
		},
	}
}
