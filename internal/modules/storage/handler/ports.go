package storage

import (
	context "context"
	io "io"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
	storage "mfncanvas/internal/platform/storage"
	assets "mfncanvas/internal/shared/assets"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	DownloadName           func(storagedto.Resource) string
	UserFromContext        func(ctx context.Context) (AuthUser, bool)
	ResourceUseCases       ResourceUseCases
	ResourceAccessUseCases ResourceAccessUseCases
	StorageUseCases        StorageUseCases
	StorageGrantsUseCases  StorageGrantsUseCases
	StorageOffloadUseCases StorageOffloadUseCases
	UploadSessionUseCases  UploadSessionUseCases
}

type ResourceUseCases struct {
	GetReadyResource                  func(ctx context.Context, userID string, id string) (storagedto.Resource, error)
	GetReadyResourceForAdmin          func(ctx context.Context, actorID string, id string) (storagedto.Resource, error)
	ResolveResourceFileAccessWithName func(resource storagedto.Resource, download bool, proxy bool, variant string, downloadName string) (*assets.ResourceAccess, error)
	GetPublicReadyResource            func(ctx context.Context, id string, expires string, signature string, variant string) (storagedto.Resource, error)
	OpenResourceFile                  func(ctx context.Context, resource storagedto.Resource, variant string, rangeHeader string) (storage.ObjectStream, error)
	HeadResourceFile                  func(ctx context.Context, resource storagedto.Resource, variant string, rangeHeader string) (storage.ObjectStream, error)
	OpenPublicEphemeralMedia          func(ctx context.Context, dateStr, fileName, expiresRaw, signature string) (storagesvc.SystemObjectStream, error)
}

type ResourceAccessUseCases struct {
	ResourceAccessBatch func(ctx context.Context, requests []storagesvc.ResourceAccessRequest) ([]storagesvc.ResourceAccessResult, error)
}

type StorageUseCases struct {
	PublicStorageConfig           func() (storagedto.PublicStorageConfig, error)
	CurrentUserStorageUsage       func(ctx context.Context) (storagesvc.UserStorageUsage, error)
	AdminListStorageObjects       func(query kernel.Query) (storagesvc.AdminStorageObjectList, error)
	AdminStorageStats             func() (storagesvc.AdminStorageStatsResult, error)
	AdminDeleteStorageObjects     func(ids []string) (storagesvc.AdminDeleteStorageResult, error)
	MaxUploadFileBytes            func() (int64, error)
	UploadStorageObjectFromReader func(ctx context.Context, filename string, contentType string, size int64, src io.Reader, meta storagesvc.UploadMediaMeta) (storagesvc.UploadedStorageObject, error)
	TestAdminStorageProvider      func(ctx context.Context, index int, providerInput *storagedto.StorageProvider, host ...string) (storagesvc.StorageConnectionTestResult, error)
	MeasureAdminStorageProvider   func(ctx context.Context, index int, providerInput *storagedto.StorageProvider) (storagesvc.StorageCapacityResult, error)
	AdminStorageSettings          func() (storagedto.AdminPrivateStorageSettingView, error)
	SaveAdminStorageSettings      func(actorID string, input storagedto.PrivateStorageSetting) (storagedto.AdminPrivateStorageSettingView, error)
}

type StorageGrantsUseCases struct {
	AdminUserStorage            func(actor userprincipal.Actor, userID string) (storagesvc.AdminUserStorageView, error)
	AdminGrantUserStorage       func(actor userprincipal.Actor, userID string, request storagesvc.AdminStorageGrantRequest) (*storagedto.UserStorageGrant, error)
	AdminRevokeUserStorageGrant func(actor userprincipal.Actor, grantID string, request storagesvc.RevokeStorageGrantRequest) (*storagedto.UserStorageGrant, error)
	UserStorageGrants           func(actor userprincipal.Actor) ([]storagedto.UserStorageGrant, error)
}

type StorageOffloadUseCases struct {
	AdminListOffloadJobs  func(actor userprincipal.Actor, query kernel.Query) (storagesvc.AdminOffloadJobList, error)
	AdminCancelOffloadJob func(actor userprincipal.Actor, id string) (*storagedto.ResourceOffloadJob, error)
}

type UploadSessionUseCases struct {
	CreateUploadSession   func(ctx context.Context, req storagesvc.CreateUploadSessionRequest) (*storagesvc.CreateUploadSessionResult, error)
	PutUploadChunk        func(ctx context.Context, uploadID string, index int, body io.Reader, contentLength int64) error
	CompleteUploadSession func(ctx context.Context, uploadID string) (storagesvc.UploadedStorageObject, error)
}
