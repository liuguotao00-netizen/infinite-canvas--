package bootstrap

import (
	"context"
	"encoding/json"

	gorm "gorm.io/gorm"

	adminsvc "mfncanvas/internal/modules/admin/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagehandler "mfncanvas/internal/modules/storage/handler"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	storage "mfncanvas/internal/platform/storage"
)

func bindStorageHTTP(store *gorm.DB, storageService storagesvc.Service, settingsApp settingsapp.Service) storagehandler.Endpoints {
	return storagehandler.Endpoints{
		DownloadName: func(resource storagedto.Resource) string {
			return storagesvc.ResourceDownloadName(resource)
		},
		UserFromContext: func(ctx context.Context) (storagehandler.AuthUser, bool) {
			return userssvc.UserFromContext(ctx)
		},
		ResourceUseCases: storagehandler.ResourceUseCases{
			GetReadyResource:                  storageService.GetReadyResource,
			GetReadyResourceForAdmin:          storageService.GetReadyResourceForAdmin,
			ResolveResourceFileAccessWithName: storageService.ResolveResourceFileAccessWithName,
			GetPublicReadyResource:            storageService.GetPublicReadyResource,
			OpenResourceFile: func(ctx context.Context, resource storagedto.Resource, variant string, rangeHeader string) (storage.ObjectStream, error) {
				return storageService.OpenResourceFileContext(ctx, resource, variant, rangeHeader)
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
			SaveAdminStorageSettings: func(actorID string, input storagedto.PrivateStorageSetting) (json.RawMessage, error) {
				view, err := storageService.SaveAdminStorageSettings(actorID, input)
				if err != nil {
					return nil, err
				}
				result, err := settingsApp.AdminSettings()
				if err != nil {
					return nil, err
				}
				return json.Marshal(adminSettingsViewWithStorage(result, view))
			},
		},
		StorageGrantsUseCases: storagehandler.StorageGrantsUseCases{
			AdminUserStorage: func(actor storagehandler.AuthUser, userID string) (storagesvc.AdminUserStorageView, error) {
				return storageService.AdminUserStorage(toStorageActor(actor), userID)
			},
			AdminGrantUserStorage: func(actor storagehandler.AuthUser, userID string, request storagesvc.AdminStorageGrantRequest) (*storagedto.UserStorageGrant, error) {
				return storageService.AdminGrantUserStorage(toStorageActor(actor), userID, request)
			},
			AdminRevokeUserStorageGrant: func(actor storagehandler.AuthUser, grantID string, request storagesvc.RevokeStorageGrantRequest) (*storagedto.UserStorageGrant, error) {
				return storageService.AdminRevokeUserStorageGrant(toStorageActor(actor), grantID, request)
			},
			UserStorageGrants: func(actor storagehandler.AuthUser) ([]storagedto.UserStorageGrant, error) {
				return storageService.UserStorageGrants(toStorageActor(actor))
			},
			ListAdminAuditEvents: func(query audit.ListQuery) (audit.AdminAuditEventList, error) {
				return adminsvc.ListAdminAuditEvents(store, query)
			},
		},
		StorageOffloadUseCases: storagehandler.StorageOffloadUseCases{
			AdminListOffloadJobs: func(actor storagehandler.AuthUser, query kernel.Query) (storagesvc.AdminOffloadJobList, error) {
				return storageService.AdminListOffloadJobs(toStorageActor(actor), query)
			},
			AdminCancelOffloadJob: func(actor storagehandler.AuthUser, id string) (*storagedto.ResourceOffloadJob, error) {
				return storageService.AdminCancelOffloadJob(toStorageActor(actor), id)
			},
		},
		UploadSessionUseCases: storagehandler.UploadSessionUseCases{
			CreateUploadSession:   storageService.CreateUploadSession,
			PutUploadChunk:        storageService.PutUploadChunk,
			CompleteUploadSession: storageService.CompleteUploadSession,
		},
	}
}

func toStorageActor(actor storagehandler.AuthUser) storagesvc.Actor {
	return storagesvc.Actor{
		ID: actor.ID, Username: actor.Username, Role: string(actor.Role), UserGroup: actor.UserGroup.Code,
	}
}
