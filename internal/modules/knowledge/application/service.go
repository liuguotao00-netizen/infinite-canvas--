// Package application 提供 knowledge 模块的薄编排入口，不直接编写底层 GORM 查询。
package application

import (
	"context"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/service"
	"mfncanvas/internal/shared/userprincipal"
)

// Service 编排 knowledge 模块的全部对外用例。
type Service struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Service {
	return &Service{db: db}
}

func (s *Service) EnsureBuiltin(ctx context.Context, force bool) (dto.BootstrapSummary, error) {
	return service.EnsureBuiltinKnowledge(ctx, s.db, force)
}

func (s *Service) ResyncBuiltin(ctx context.Context, actor userprincipal.Actor) (dto.BootstrapSummary, error) {
	return service.ResyncBuiltinKnowledge(ctx, s.db, actor)
}

func (s *Service) Search(ctx context.Context, input dto.SearchInput) (dto.SearchResult, error) {
	return service.SearchKnowledge(ctx, s.db, input)
}

func (s *Service) ListUserSources(ctx context.Context, userID string) (dto.UserSourcesResponse, error) {
	return service.ListUserSources(ctx, s.db, userID)
}

func (s *Service) CreateUserSource(ctx context.Context, userID string, req dto.CreateUserSourceRequest) (dto.SourceItem, error) {
	return service.CreateUserSource(ctx, s.db, userID, req)
}

func (s *Service) UpdateUserSource(ctx context.Context, userID, sourceID string, req dto.UpdateUserSourceRequest) (dto.SourceItem, error) {
	return service.UpdateUserSource(ctx, s.db, userID, sourceID, req)
}

func (s *Service) DeleteUserSource(ctx context.Context, userID, sourceID string) error {
	return service.DeleteUserSource(ctx, s.db, userID, sourceID)
}

func (s *Service) ListUserSourceEntries(ctx context.Context, userID, sourceID string) ([]dto.EntryItem, error) {
	return service.ListUserSourceEntries(ctx, s.db, userID, sourceID)
}

func (s *Service) CreateUserEntries(ctx context.Context, userID, sourceID string, req dto.CreateUserEntryRequest) ([]dto.EntryItem, error) {
	return service.CreateUserEntries(ctx, s.db, userID, sourceID, req)
}

func (s *Service) UpdateUserEntry(ctx context.Context, userID, entryID string, req dto.UpdateUserEntryRequest) (dto.EntryItem, error) {
	return service.UpdateUserEntry(ctx, s.db, userID, entryID, req)
}

func (s *Service) DeleteUserEntry(ctx context.Context, userID, entryID string) error {
	return service.DeleteUserEntry(ctx, s.db, userID, entryID)
}

func (s *Service) GetAdminStats(ctx context.Context) (dto.AdminStatsResponse, error) {
	return service.GetAdminStats(ctx, s.db)
}

func (s *Service) SetSystemSourceEnabled(ctx context.Context, actor userprincipal.Actor, sourceID string, enabled bool) (dto.SourceItem, error) {
	return service.SetSystemSourceEnabled(ctx, s.db, actor, sourceID, enabled)
}

func (s *Service) QueryAdminEntries(ctx context.Context, req dto.AdminEntryPageRequest) (dto.AdminEntryPageResponse, error) {
	return service.QueryAdminEntries(ctx, s.db, req)
}

func (s *Service) ReviewSystemEntry(ctx context.Context, actor userprincipal.Actor, entryID, status string) (dto.EntryItem, error) {
	return service.ReviewSystemEntry(ctx, s.db, actor, entryID, status)
}

func (s *Service) CreateAdminEntry(ctx context.Context, actor userprincipal.Actor, req dto.AdminCreateEntryRequest) (dto.EntryItem, error) {
	return service.CreateAdminEntry(ctx, s.db, actor, req)
}

func (s *Service) UpdateAdminEntry(ctx context.Context, actor userprincipal.Actor, entryID string, req dto.AdminUpdateEntryRequest) (dto.EntryItem, error) {
	return service.UpdateAdminEntry(ctx, s.db, actor, entryID, req)
}

func (s *Service) DeleteAdminEntry(ctx context.Context, actor userprincipal.Actor, entryID string) error {
	return service.DeleteAdminEntry(ctx, s.db, actor, entryID)
}

func (s *Service) BrowseAdminCategories(req dto.AdminCategoryPageRequest) (dto.AdminCategoryPageResponse, error) {
	return service.BrowseAdminCategories(req)
}

func (s *Service) ListActiveStylePresets(ctx context.Context) ([]dto.StylePresetItem, error) {
	return service.ListActiveStylePresets(ctx, s.db)
}

func (s *Service) ImportAdminEntries(ctx context.Context, actor userprincipal.Actor, req dto.AdminImportEntriesRequest) (dto.AdminImportEntriesResponse, error) {
	return service.ImportAdminEntries(ctx, s.db, actor, req)
}

// PurgeUserKnowledgeTx 在删号/注销外层事务内级联删除指定用户的私有 knowledge_entries 与 knowledge_sources，
// 供 bootstrap 装配接入 auth.PurgeUserDataTx。
func (s *Service) PurgeUserKnowledgeTx(ctx context.Context, tx *gorm.DB, userID string) error {
	return service.PurgeUserKnowledgeTx(ctx, tx, userID)
}
