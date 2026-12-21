package storage

import (
	context "context"
	json "encoding/json"
	io "io"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	storage "mfncanvas/internal/platform/storage"
	assets "mfncanvas/internal/shared/assets"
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
	GetReadyResource                  func(userID string, id string) (storagedto.Resource, error)
	GetReadyResourceForAdmin          func(actorID string, id string) (storagedto.Resource, error)
	ResolveResourceFileAccessWithName func(resource storagedto.Resource, download bool, proxy bool, variant string, downloadName string) (*assets.ResourceAccess, error)
	GetPublicReadyResource            func(id string, expires string, signature string, variant string) (storagedto.Resource, error)
	OpenResourceFile                  func(ctx context.Context, resource storagedto.Resource, variant string, rangeHeader string) (storage.ObjectStream, error)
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
	SaveAdminStorageSettings      func(actorID string, input storagedto.PrivateStorageSetting) (json.RawMessage, error)
}

type StorageGrantsUseCases struct {
	AdminUserStorage            func(actor AuthUser, userID string) (storagesvc.AdminUserStorageView, error)
	AdminGrantUserStorage       func(actor AuthUser, userID string, request storagesvc.AdminStorageGrantRequest) (*storagedto.UserStorageGrant, error)
	AdminRevokeUserStorageGrant func(actor AuthUser, grantID string, request storagesvc.RevokeStorageGrantRequest) (*storagedto.UserStorageGrant, error)
	UserStorageGrants           func(actor AuthUser) ([]storagedto.UserStorageGrant, error)
	ListAdminAuditEvents        func(query audit.ListQuery) (audit.AdminAuditEventList, error)
}

type StorageOffloadUseCases struct {
	AdminListOffloadJobs  func(actor AuthUser, query kernel.Query) (storagesvc.AdminOffloadJobList, error)
	AdminCancelOffloadJob func(actor AuthUser, id string) (*storagedto.ResourceOffloadJob, error)
}

type UploadSessionUseCases struct {
	CreateUploadSession   func(ctx context.Context, req storagesvc.CreateUploadSessionRequest) (*storagesvc.CreateUploadSessionResult, error)
	PutUploadChunk        func(ctx context.Context, uploadID string, index int, body io.Reader, contentLength int64) error
	CompleteUploadSession func(ctx context.Context, uploadID string) (storagesvc.UploadedStorageObject, error)
}
