package bootstrap

import (
	"context"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagehandler "mfncanvas/internal/modules/storage/handler"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userssvc "mfncanvas/internal/modules/users/service"
	storage "mfncanvas/internal/platform/storage"
)

func bindStorageHTTP(storageService storagesvc.Service) storagehandler.Endpoints {
	return storagehandler.Endpoints{
		DownloadName:    storagesvc.ResourceDownloadName,
		UserFromContext: userssvc.UserFromContext,
		ResourceUseCases: storagehandler.ResourceUseCases{
			GetReadyResource: func(ctx context.Context, userID string, id string) (storagedto.Resource, error) {
				return storageService.WithContext(ctx).GetReadyResource(userID, id)
			},
			GetReadyResourceForAdmin: func(ctx context.Context, actorID string, id string) (storagedto.Resource, error) {
				return storageService.WithContext(ctx).GetReadyResourceForAdmin(actorID, id)
			},
			ResolveResourceFileAccessWithName: storageService.ResolveResourceFileAccessWithName,
			GetPublicReadyResource: func(ctx context.Context, id string, expires string, signature string, variant string) (storagedto.Resource, error) {
				return storageService.WithContext(ctx).GetPublicReadyResource(id, expires, signature, variant)
			},
			OpenPublicEphemeralMedia: storageService.OpenPublicEphemeralMedia,
			OpenResourceFile: func(ctx context.Context, resource storagedto.Resource, variant string, rangeHeader string) (storage.ObjectStream, error) {
				return storageService.WithContext(ctx).OpenResourceFileContext(ctx, resource, variant, rangeHeader)
			},
			HeadResourceFile: func(ctx context.Context, resource storagedto.Resource, variant string, rangeHeader string) (storage.ObjectStream, error) {
				return storageService.WithContext(ctx).HeadResourceFileContext(ctx, resource, variant, rangeHeader)
			},
		},
		ResourceAccessUseCases: storagehandler.ResourceAccessUseCases{
			ResourceAccessBatch: storageService.ResourceAccessBatch,
		},
		StorageUseCases: storagehandler.StorageUseCases{
			PublicStorageConfig:           storageService.PublicStorageConfig,
			CurrentUserStorageUsage:       storageService.CurrentUserStorageUsage,
			AdminListStorageObjects:       storageService.AdminListStorageObjects,
			AdminStorageStats:             storageService.AdminStorageStats,
			AdminDeleteStorageObjects:     storageService.AdminDeleteStorageObjects,
			MaxUploadFileBytes:            storageService.MaxUploadFileBytes,
			UploadStorageObjectFromReader: storageService.UploadStorageObjectFromReader,
			TestAdminStorageProvider:      storageService.TestAdminStorageProviderContext,
			MeasureAdminStorageProvider:   storageService.MeasureAdminStorageProviderContext,
			AdminStorageSettings:          storageService.AdminStorageSettingsView,
			SaveAdminStorageSettings:      storageService.SaveAdminStorageSettings,
		},
		StorageGrantsUseCases: storagehandler.StorageGrantsUseCases{
			AdminUserStorage:            storageService.AdminUserStorage,
			AdminGrantUserStorage:       storageService.AdminGrantUserStorage,
			AdminRevokeUserStorageGrant: storageService.AdminRevokeUserStorageGrant,
			UserStorageGrants:           storageService.UserStorageGrants,
		},
		StorageOffloadUseCases: storagehandler.StorageOffloadUseCases{
			AdminListOffloadJobs:  storageService.AdminListOffloadJobs,
			AdminCancelOffloadJob: storageService.AdminCancelOffloadJob,
		},
		UploadSessionUseCases: storagehandler.UploadSessionUseCases{
			CreateUploadSession:   storageService.CreateUploadSession,
			PutUploadChunk:        storageService.PutUploadChunk,
			CompleteUploadSession: storageService.CompleteUploadSession,
		},
	}
}
