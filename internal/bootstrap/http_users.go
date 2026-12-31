package bootstrap

import (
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
			ListUserVoices:  usersApp.ListUserVoices,
			CreateUserVoice: usersApp.CreateUserVoice,
			UpdateUserVoice: usersApp.UpdateUserVoice,
			DeleteUserVoice: usersApp.DeleteUserVoice,
		},
		AnchorCardsUseCases: usershandler.AnchorCardsUseCases{
			ListCharacterCards:  usersApp.ListCharacterCards,
			CreateCharacterCard: usersApp.CreateCharacterCard,
			GetCharacterCard:    usersApp.GetCharacterCard,
			UpdateCharacterCard: usersApp.UpdateCharacterCard,
			DeleteCharacterCard: usersApp.DeleteCharacterCard,
			ListProductCards:    usersApp.ListProductCards,
			CreateProductCard:   usersApp.CreateProductCard,
			GetProductCard:      usersApp.GetProductCard,
			UpdateProductCard:   usersApp.UpdateProductCard,
			DeleteProductCard:   usersApp.DeleteProductCard,
		},
	}
}
