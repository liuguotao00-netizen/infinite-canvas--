package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/model"
	"mfncanvas/internal/modules/poselibrary/repository"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// Stats 返回姿势库全局汇总统计。
func (s *Service) Stats(ctx context.Context) (dto.Stats, error) {
	rows, err := s.repo.StatusCounts(ctx)
	if err != nil {
		return dto.Stats{}, err
	}
	var stats dto.Stats
	for _, row := range rows {
		stats.Total += row.Count
		switch row.Status {
		case dto.StatusReady:
			stats.Ready += row.Count
		case dto.StatusPending:
			stats.Pending += row.Count
		case dto.StatusFailed:
			stats.Failed += row.Count
		}
		if row.Enabled {
			stats.Enabled += row.Count
		}
	}
	return stats, nil
}

// AdminList 返回管理端姿势条目分页列表、汇总统计、来源清单与按体系聚合统计。
func (s *Service) AdminList(ctx context.Context, query dto.AdminQuery) (dto.AdminPage, error) {
	status := strings.TrimSpace(query.Status)
	switch status {
	case "", dto.StatusPending, dto.StatusReady, dto.StatusFailed:
	default:
		return dto.AdminPage{}, kernel.BadRequest("同步状态无效")
	}
	page, pageSize := normalizePage(query.Page, query.PageSize, maxAdminPageSize)
	items, total, err := s.repo.AdminListItems(ctx, repository.Filter{
		Keyword:   clip(query.Keyword, 80),
		SourceKey: clip(query.SourceKey, 64),
		System:    clip(query.System, 120),
		Status:    status,
	}, pageSize, (page-1)*pageSize)
	if err != nil {
		return dto.AdminPage{}, err
	}
	views := make([]dto.AdminItem, 0, len(items))
	for _, item := range items {
		views = append(views, toAdminItem(item))
	}

	stats, err := s.Stats(ctx)
	if err != nil {
		return dto.AdminPage{}, err
	}
	srcRows, err := s.repo.ListSources(ctx)
	if err != nil {
		return dto.AdminPage{}, err
	}
	sources := make([]dto.SourceView, 0, len(srcRows))
	for _, src := range srcRows {
		sources = append(sources, toSourceView(src))
	}

	sysRows, err := s.repo.SystemSummaries(ctx)
	if err != nil {
		return dto.AdminPage{}, err
	}
	systems := make([]dto.SystemSummary, 0, len(sysRows))
	for _, row := range sysRows {
		systems = append(systems, dto.SystemSummary{
			SourceKey: row.SourceKey,
			System:    row.System,
			Total:     row.Total,
			Ready:     row.Ready,
			Pending:   row.Pending,
			Failed:    row.Failed,
			Enabled:   row.Enabled,
		})
	}

	return dto.AdminPage{
		Items:    views,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Stats:    stats,
		Sources:  sources,
		Systems:  systems,
	}, nil
}

func (s *Service) adminItem(ctx context.Context, id string) (*model.PoseLibraryItem, error) {
	id = strings.TrimSpace(id)
	if !validItemID(id) {
		return nil, kernel.NotFound("姿势不存在")
	}
	item, err := s.repo.GetItem(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("姿势不存在")
		}
		return nil, err
	}
	return item, nil
}

func requirePoseAdmin(actor userprincipal.Actor) error {
	if !actor.IsAdmin() {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

// CreateCustomItem 保存管理员上传的单张自建姿势图：事务外双写对象存储，事务内原子落库并写强枚举审计。
func (s *Service) CreateCustomItem(ctx context.Context, actor userprincipal.Actor, req dto.CreateItemRequest) (dto.AdminItem, error) {
	if err := requirePoseAdmin(actor); err != nil {
		return dto.AdminItem{}, err
	}
	name := clip(req.Name, 200)
	if name == "" {
		return dto.AdminItem{}, kernel.BadRequest("请填写姿势名称")
	}
	system := clip(req.System, 120)
	if system == "" {
		return dto.AdminItem{}, kernel.BadRequest("请填写姿势体系")
	}
	category := clip(req.Category, 120)
	if category == "" {
		category = "其他"
	}
	if isAdultContent(system, category, name, req.Keywords) {
		return dto.AdminItem{}, kernel.BadRequest("内容包含受限成人向词汇，禁止入库")
	}
	if int64(len(req.Data)) > MaxImageBytes {
		return dto.AdminItem{}, kernel.BadRequest("姿势图不能超过 20 MB")
	}

	original, err := inspectImage(req.Data)
	if err != nil {
		return dto.AdminItem{}, err
	}
	thumb, err := makeThumbnail(original)
	if err != nil {
		return dto.AdminItem{}, err
	}

	now := time.Now().UTC()
	source := &model.PoseLibrarySource{
		ID:          kernel.PrefixedID("psrc"),
		SourceKey:   dto.SourceCustom,
		Name:        "站点自建",
		Attribution: "本站管理员上传",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	maxOrder, err := s.repo.MaxSortOrder(ctx)
	if err != nil {
		return dto.AdminItem{}, err
	}

	id := kernel.PrefixedID("pose")
	imageKey, thumbKey, err := s.putPoseObjects(ctx, id, original, thumb)
	if err != nil {
		return dto.AdminItem{}, err
	}

	code := clip(req.Code, 64)
	groupKey := clip(req.GroupKey, 128)
	if groupKey == "" {
		if code != "" {
			groupKey = dto.SourceCustom + ":" + code
		} else {
			groupKey = dto.SourceCustom + ":" + id
		}
	} else if !strings.Contains(groupKey, ":") {
		groupKey = clip(dto.SourceCustom+":"+groupKey, 128)
	}
	angle := normalizeAngle(req.Angle)
	keywords := normalizeKeywords(req.Keywords)

	item := &model.PoseLibraryItem{
		ID:              id,
		SourceKey:       dto.SourceCustom,
		ItemKey:         id,
		GroupKey:        groupKey,
		Code:            code,
		SystemName:      system,
		Category:        category,
		Name:            name,
		Angle:           angle,
		Keywords:        keywords,
		SortOrder:       maxOrder + 1,
		Enabled:         true,
		Status:          dto.StatusReady,
		ImageStorageKey: imageKey,
		ThumbStorageKey: thumbKey,
		Width:           original.width,
		Height:          original.height,
		MimeType:        original.mime,
		SizeBytes:       int64(len(original.data)),
		SyncedAt:        &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.UpsertSource(ctx, source); err != nil {
			return err
		}
		if err := txRepo.CreateItem(ctx, item); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "pose_library.item.create", string(audit.TargetTypePoseLibraryItem), item.ID, "新增姿势参考图："+item.Name, map[string]any{
			"system":   item.SystemName,
			"category": item.Category,
			"angle":    item.Angle,
		})
	}); err != nil {
		s.deletePoseObjectsBestEffort(ctx, imageKey, thumbKey)
		return dto.AdminItem{}, err
	}
	return toAdminItem(*item), nil
}

// UpdateItem 单事务更新单条姿势元数据与启停状态并写入强枚举审计日志。
func (s *Service) UpdateItem(ctx context.Context, actor userprincipal.Actor, id string, req dto.UpdateItemRequest) (dto.AdminItem, error) {
	if err := requirePoseAdmin(actor); err != nil {
		return dto.AdminItem{}, err
	}
	item, err := s.adminItem(ctx, id)
	if err != nil {
		return dto.AdminItem{}, err
	}
	fields := map[string]any{}
	if req.Name != nil {
		next := clip(*req.Name, 200)
		if next == "" {
			return dto.AdminItem{}, kernel.BadRequest("名称不能为空")
		}
		item.Name = next
		fields["name"] = next
	}
	if req.System != nil {
		next := clip(*req.System, 120)
		if next == "" {
			return dto.AdminItem{}, kernel.BadRequest("体系不能为空")
		}
		item.SystemName = next
		fields["system_name"] = next
	}
	if req.Category != nil {
		next := clip(*req.Category, 120)
		item.Category = next
		fields["category"] = next
	}
	if req.Angle != nil {
		item.Angle = normalizeAngle(*req.Angle)
		fields["angle"] = item.Angle
	}
	if req.Code != nil {
		item.Code = clip(*req.Code, 64)
		fields["code"] = item.Code
	}
	if req.Keywords != nil {
		item.Keywords = normalizeKeywords(*req.Keywords)
		fields["keywords"] = item.Keywords
	}
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
		fields["enabled"] = item.Enabled
	}
	if isAdultContent(item.SystemName, item.Category, item.Name, item.Keywords) {
		return dto.AdminItem{}, kernel.BadRequest("内容包含受限成人向词汇，禁止保存")
	}
	if len(fields) == 0 {
		return toAdminItem(*item), nil
	}
	item.UpdatedAt = time.Now().UTC()
	fields["updated_at"] = item.UpdatedAt
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		affected, err := s.repo.WithTx(tx).UpdateItemFields(ctx, item.ID, fields)
		if err != nil {
			return err
		}
		if affected == 0 {
			return kernel.NotFound("姿势不存在")
		}
		return audit.AppendAdminAudit(tx, actor.ID, "pose_library.item.update", string(audit.TargetTypePoseLibraryItem), item.ID, "更新姿势参考图："+item.Name, map[string]any{
			"system":  item.SystemName,
			"enabled": item.Enabled,
		})
	}); err != nil {
		return dto.AdminItem{}, err
	}
	return toAdminItem(*item), nil
}

// DeleteItem 单事务删除单条姿势记录并写入强枚举审计，提交后再事务外清理姿势库对象存储文件。
func (s *Service) DeleteItem(ctx context.Context, actor userprincipal.Actor, id string) (dto.AdminItem, error) {
	if err := requirePoseAdmin(actor); err != nil {
		return dto.AdminItem{}, err
	}
	item, err := s.adminItem(ctx, id)
	if err != nil {
		return dto.AdminItem{}, err
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := s.repo.WithTx(tx).DeleteItemsByIDs(ctx, []string{item.ID}); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "pose_library.item.delete", string(audit.TargetTypePoseLibraryItem), item.ID, "删除姿势参考图："+item.Name, map[string]any{
			"sourceKey": item.SourceKey,
			"system":    item.SystemName,
		})
	}); err != nil {
		return dto.AdminItem{}, err
	}
	// DB 提交删除后在事务外清理对象存储，避免长 IO 持锁；失败记告警日志。
	s.deletePoseObjectsBestEffort(ctx, item.ImageStorageKey, item.ThumbStorageKey)
	return toAdminItem(*item), nil
}

// Bulk 在单一事务内按来源与体系批量执行 enable / disable / resync / delete 并原子写入强枚举审计。
func (s *Service) Bulk(ctx context.Context, actor userprincipal.Actor, req dto.BulkRequest) (dto.BulkResult, error) {
	if err := requirePoseAdmin(actor); err != nil {
		return dto.BulkResult{}, err
	}
	action := strings.TrimSpace(req.Action)
	switch action {
	case "enable", "disable", "resync", "delete":
	default:
		return dto.BulkResult{}, kernel.BadRequest("批量操作无效，仅支持 enable/disable/resync/delete")
	}
	system := clip(req.System, 120)
	sourceKey := clip(req.SourceKey, 64)
	if system == "" {
		return dto.BulkResult{}, kernel.BadRequest("请指定要批量操作的体系")
	}

	items, err := s.repo.ListItemsByFilter(ctx, repository.Filter{
		SourceKey: sourceKey,
		System:    system,
	})
	if err != nil {
		return dto.BulkResult{}, err
	}
	if len(items) == 0 {
		return dto.BulkResult{Affected: 0}, nil
	}

	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	now := time.Now().UTC()
	var affected int64
	targetID := sourceKey
	if targetID == "" {
		targetID = system
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		switch action {
		case "enable":
			affected, err = txRepo.SetItemsEnabled(ctx, ids, true, now)
		case "disable":
			affected, err = txRepo.SetItemsEnabled(ctx, ids, false, now)
		case "resync":
			affected, err = txRepo.RequeueItems(ctx, ids, now)
		case "delete":
			affected, err = txRepo.DeleteItemsByIDs(ctx, ids)
		}
		if err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "pose_library.system.bulk", string(audit.TargetTypePoseLibrarySource), targetID,
			fmt.Sprintf("姿势库体系批量操作（%s）：%s，影响 %d 条", action, system, affected),
			map[string]any{
				"action":    action,
				"sourceKey": sourceKey,
				"system":    system,
				"affected":  affected,
			})
	}); err != nil {
		return dto.BulkResult{}, err
	}
	if action == "delete" {
		keys := make([]string, 0, len(items)*2)
		for _, item := range items {
			keys = append(keys, item.ImageStorageKey, item.ThumbStorageKey)
		}
		s.deletePoseObjectsBestEffort(ctx, keys...)
	}
	return dto.BulkResult{Affected: affected}, nil
}
