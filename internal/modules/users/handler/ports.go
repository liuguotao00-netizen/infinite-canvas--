package users

import (
	context "context"
	json "encoding/json"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext     func(ctx context.Context) (AuthUser, bool)
	AssetsUseCases      AssetsUseCases
	UserAssetsUseCases  UserAssetsUseCases
	UserDataUseCases    UserDataUseCases
	UserGroupsUseCases  UserGroupsUseCases
	UserVoicesUseCases  UserVoicesUseCases
	AnchorCardsUseCases AnchorCardsUseCases
}

type AssetsUseCases struct {
	ListAssets  func(q kernel.Query) (usersdto.OfficialAssetList, error)
	SaveAsset   func(item usersdto.OfficialAsset) (usersdto.OfficialAsset, error)
	DeleteAsset func(id string) error
}

type UserAssetsUseCases struct {
	CurrentAssetsPage           func(actor AuthUser, page int, pageSize int, filter usersdto.AssetPageFilter) (usersdto.AssetPage, error)
	UpsertCurrentAssetJSON      func(actor AuthUser, id string, raw json.RawMessage) (*usersdto.Asset, error)
	DeleteCurrentAssets         func(actor AuthUser, ids []string, purge bool) error
	CurrentAssetsByIDs          func(actor AuthUser, ids []string) ([]json.RawMessage, error)
	CurrentAssetsByResourceKeys func(ctx context.Context, actor AuthUser, resourceKeys []string) ([]json.RawMessage, error)
	CurrentAssetFolders         func(actor AuthUser) ([]usersdto.AssetFolder, error)
	CreateCurrentAssetFolder    func(actor AuthUser, req userssvc.CreateUserAssetFolderRequest) (usersdto.AssetFolder, error)
	UpdateCurrentAssetFolder    func(actor AuthUser, folderID string, req userssvc.UpdateUserAssetFolderRequest) (usersdto.AssetFolder, error)
	DeleteCurrentAssetFolder    func(actor AuthUser, folderID string) error
	MoveCurrentAssetsToFolder   func(actor AuthUser, req userssvc.MoveUserAssetsRequest) error
}

type UserDataUseCases struct {
	CurrentUserConfig          func(ctx context.Context) (userssvc.UserConfigPayload, error)
	SaveCurrentUserModelConfig func(ctx context.Context, raw json.RawMessage) (userssvc.UserConfigPayload, error)
	CurrentUserDataSnapshot    func(ctx context.Context) (userssvc.UserDataSnapshot, error)
}

type UserGroupsUseCases struct {
	ListUserGroups  func(actor userprincipal.Actor) (userssvc.UserGroupListView, error)
	CreateUserGroup func(actor userprincipal.Actor, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error)
	UpdateUserGroup func(actor userprincipal.Actor, id string, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error)
	DeleteUserGroup func(actor userprincipal.Actor, id string) error
}

type UserVoicesUseCases struct {
	ListUserVoices  func(ctx context.Context, actor AuthUser) ([]usersdto.UserVoice, error)
	CreateUserVoice func(ctx context.Context, actor AuthUser, req usersdto.CreateUserVoiceRequest) (usersdto.UserVoice, error)
	UpdateUserVoice func(ctx context.Context, actor AuthUser, id string, req usersdto.UpdateUserVoiceRequest) (usersdto.UserVoice, error)
	DeleteUserVoice func(ctx context.Context, actor AuthUser, id string) error
}

// AnchorCardsUseCases 绑定独立角色卡库与商品卡库 CRUD 用例。
type AnchorCardsUseCases struct {
	ListCharacterCards  func(ctx context.Context, actor AuthUser, filter usersdto.CharacterCardListFilter) (usersdto.CharacterCardListResponse, error)
	CreateCharacterCard func(ctx context.Context, actor AuthUser, req usersdto.SaveCharacterCardRequest) (usersdto.CharacterCardDTO, error)
	GetCharacterCard    func(ctx context.Context, actor AuthUser, id string) (usersdto.CharacterCardDTO, error)
	UpdateCharacterCard func(ctx context.Context, actor AuthUser, id string, req usersdto.SaveCharacterCardRequest) (usersdto.CharacterCardDTO, error)
	DeleteCharacterCard func(ctx context.Context, actor AuthUser, id string) error
	ListProductCards    func(ctx context.Context, actor AuthUser, filter usersdto.ProductCardListFilter) (usersdto.ProductCardListResponse, error)
	CreateProductCard   func(ctx context.Context, actor AuthUser, req usersdto.SaveProductCardRequest) (usersdto.ProductCardDTO, error)
	GetProductCard      func(ctx context.Context, actor AuthUser, id string) (usersdto.ProductCardDTO, error)
	UpdateProductCard   func(ctx context.Context, actor AuthUser, id string, req usersdto.SaveProductCardRequest) (usersdto.ProductCardDTO, error)
	DeleteProductCard   func(ctx context.Context, actor AuthUser, id string) error
}
