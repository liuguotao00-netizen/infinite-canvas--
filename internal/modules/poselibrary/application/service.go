// Package application 提供 poselibrary 模块的薄编排入口，不直接编写底层 GORM 查询。
package application

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/userprincipal"
)

const syncHTTPTimeout = 20 * time.Second

type storageResourceAdapter struct {
	storage storagesvc.Service
}

func (a storageResourceAdapter) CreateUserImageResource(ctx context.Context, userID, fileName, mimeType string, data []byte, width, height int) (dto.CopiedResourceView, error) {
	stored, err := a.storage.UploadUserResourceContext(ctx, userID, fileName, mimeType, data, "", width, height, 0)
	if err != nil {
		return dto.CopiedResourceView{}, err
	}
	return dto.CopiedResourceView{
		ID:         stored.ID,
		StorageKey: stored.StorageKey,
		URL:        stored.URL,
		Width:      stored.Width,
		Height:     stored.Height,
		Size:       stored.Bytes,
		MimeType:   stored.MimeType,
	}, nil
}

// Service 编排 poselibrary 模块的全部对外用例。
type Service struct {
	svc *service.Service
}

func New(db *gorm.DB, storageSvc storagesvc.Service, pool *outbound.Pool, logger *slog.Logger) *Service {
	var httpClient = pool.OutboundHTTPClient(syncHTTPTimeout)
	return &Service{
		svc: service.New(db, service.Deps{
			Objects:       storageSvc,
			UserResources: storageResourceAdapter{storage: storageSvc},
			HTTPClient:    httpClient,
			Logger:        logger,
		}),
	}
}

func (s *Service) Catalog(ctx context.Context, query dto.CatalogQuery) (dto.CatalogPage, error) {
	return s.svc.Catalog(ctx, query)
}

func (s *Service) ReadItemFileWithETag(ctx context.Context, isAdmin bool, id, variant, ifNoneMatch string) (dto.ItemFileData, error) {
	return s.svc.ReadItemFileWithETag(ctx, isAdmin, id, variant, ifNoneMatch)
}

func (s *Service) CopyToUserResources(ctx context.Context, userID string, isAdmin bool, req dto.CopyRequest) (dto.CopyResponse, error) {
	return s.svc.CopyToUserResources(ctx, userID, isAdmin, req)
}

func (s *Service) AdminList(ctx context.Context, query dto.AdminQuery) (dto.AdminPage, error) {
	return s.svc.AdminList(ctx, query)
}

func (s *Service) CreateCustomItem(ctx context.Context, actor userprincipal.Actor, req dto.CreateItemRequest) (dto.AdminItem, error) {
	return s.svc.CreateCustomItem(ctx, actor, req)
}

func (s *Service) UpdateItem(ctx context.Context, actor userprincipal.Actor, id string, req dto.UpdateItemRequest) (dto.AdminItem, error) {
	return s.svc.UpdateItem(ctx, actor, id, req)
}

func (s *Service) DeleteItem(ctx context.Context, actor userprincipal.Actor, id string) (dto.AdminItem, error) {
	return s.svc.DeleteItem(ctx, actor, id)
}

func (s *Service) Bulk(ctx context.Context, actor userprincipal.Actor, req dto.BulkRequest) (dto.BulkResult, error) {
	return s.svc.Bulk(ctx, actor, req)
}

func (s *Service) PreviewImport(ctx context.Context, req dto.ImportPreviewRequest) (dto.ImportPreviewResult, error) {
	return s.svc.PreviewImport(ctx, req)
}

func (s *Service) Import(ctx context.Context, actor userprincipal.Actor, req dto.ImportRequest) (dto.ImportResult, error) {
	return s.svc.Import(ctx, actor, req)
}

func (s *Service) SyncImages(ctx context.Context, actor userprincipal.Actor, req dto.SyncRequest) (dto.SyncResult, error) {
	return s.svc.SyncImages(ctx, actor, req)
}
