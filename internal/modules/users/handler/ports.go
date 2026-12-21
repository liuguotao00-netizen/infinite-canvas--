package users

import (
	context "context"
	json "encoding/json"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext    func(ctx context.Context) (AuthUser, bool)
	AssetsUseCases     AssetsUseCases
	UserAssetsUseCases UserAssetsUseCases
	UserDataUseCases   UserDataUseCases
	UserGroupsUseCases UserGroupsUseCases
}

type AssetsUseCases struct {
	ListAssets  func(q kernel.Query) (OfficialAssetList, error)
	SaveAsset   func(item OfficialAsset) (OfficialAsset, error)
	DeleteAsset func(id string) error
}

type UserAssetsUseCases struct {
	CurrentAssetsPage         func(actor AuthUser, page int, pageSize int, filter AssetPageFilter) (AssetPage, error)
	UpsertCurrentAssetJSON    func(actor AuthUser, id string, raw json.RawMessage) (*Asset, error)
	DeleteCurrentAssets       func(actor AuthUser, ids []string) error
	CurrentAssetsByIDs        func(actor AuthUser, ids []string) ([]json.RawMessage, error)
	CurrentAssetFolders       func(actor AuthUser) ([]AssetFolder, error)
	CreateCurrentAssetFolder  func(actor AuthUser, req userssvc.CreateUserAssetFolderRequest) (AssetFolder, error)
	UpdateCurrentAssetFolder  func(actor AuthUser, folderID string, req userssvc.UpdateUserAssetFolderRequest) (AssetFolder, error)
	DeleteCurrentAssetFolder  func(actor AuthUser, folderID string) error
	MoveCurrentAssetsToFolder func(actor AuthUser, req userssvc.MoveUserAssetsRequest) error
}

type UserDataUseCases struct {
	CurrentUserConfig          func(ctx context.Context) (userssvc.UserConfigPayload, error)
	SaveCurrentUserModelConfig func(ctx context.Context, raw json.RawMessage) (userssvc.UserConfigPayload, error)
	CurrentUserDataSnapshot    func(ctx context.Context) (userssvc.UserDataSnapshot, error)
}

type UserGroupsUseCases struct {
	ListUserGroups  func(actor AuthUser) (userssvc.UserGroupListView, error)
	CreateUserGroup func(actor AuthUser, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error)
	UpdateUserGroup func(actor AuthUser, id string, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error)
	DeleteUserGroup func(actor AuthUser, id string) error
}
