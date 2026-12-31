package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/model"
	"mfncanvas/internal/modules/knowledge/repository"
	"mfncanvas/internal/modules/knowledge/taxonomy"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// GetAdminStats 返回管理后台知识库治理概览数据。
func GetAdminStats(ctx context.Context, db *gorm.DB) (dto.AdminStatsResponse, error) {
	store := repository.NewStore(db)
	now := time.Now().UTC()
	sources, counts, err := store.ListSourcesByScope(ctx, dto.ScopeSystem, "")
	if err != nil {
		return dto.AdminStatsResponse{}, err
	}
	agg, err := store.AggregateSystemStats(ctx, now)
	if err != nil {
		return dto.AdminStatsResponse{}, err
	}
	sourceItems := make([]dto.SourceItem, 0, len(sources))
	var dupTotal int64
	for _, src := range sources {
		dupTotal += int64(src.DuplicateCount)
		sourceItems = append(sourceItems, sourceToDTO(src, counts[src.ID]))
	}
	return dto.AdminStatsResponse{
		SourceCount:       int64(len(sourceItems)),
		EntryCount:        agg.Total,
		ApprovedCount:     agg.Approved,
		PendingCount:      agg.Pending,
		RejectedCount:     agg.Rejected,
		ExpiredCount:      agg.Expired,
		LastSyncDuplicate: dupTotal,
		CategoryCoverage:  agg.CategoryCoverage,
		DomainCoverage:    agg.DomainCoverage,
		Sources:           sourceItems,
	}, nil
}

func requireKnowledgeAdmin(actor userprincipal.Actor) error {
	if !actor.IsAdmin() {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

// SetSystemSourceEnabled 在单一事务内启用或停用指定系统知识源并写入强枚举审计日志。
func SetSystemSourceEnabled(ctx context.Context, db *gorm.DB, actor userprincipal.Actor, sourceID string, enabled bool) (dto.SourceItem, error) {
	if err := requireKnowledgeAdmin(actor); err != nil {
		return dto.SourceItem{}, err
	}
	store := repository.NewStore(db)
	src, found, err := store.GetSourceByID(ctx, strings.TrimSpace(sourceID))
	if err != nil {
		return dto.SourceItem{}, err
	}
	if !found || src.Scope != dto.ScopeSystem {
		return dto.SourceItem{}, kernel.NotFound("系统知识源不存在")
	}
	status := dto.StatusDisabled
	action := "knowledge.source.disable"
	summary := "停用系统知识源：" + src.Name
	if enabled {
		status = dto.StatusActive
		action = "knowledge.source.enable"
		summary = "启用系统知识源：" + src.Name
	}
	now := time.Now().UTC()
	var cnt int64
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStore := store.WithTx(tx)
		if _, err := txStore.UpdateSourceFields(ctx, src.ID, map[string]any{
			"status":     status,
			"updated_at": now,
		}); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, action, string(audit.TargetTypeKnowledgeSource), src.ID, summary, map[string]any{"enabled": enabled}); err != nil {
			return err
		}
		var cntErr error
		cnt, cntErr = txStore.CountEntriesBySource(ctx, src.ID)
		return cntErr
	}); err != nil {
		return dto.SourceItem{}, err
	}
	src.Status = status
	src.UpdatedAt = now
	return sourceToDTO(*src, cnt), nil
}

// QueryAdminEntries 分页查询管理端系统知识条目。
func QueryAdminEntries(ctx context.Context, db *gorm.DB, req dto.AdminEntryPageRequest) (dto.AdminEntryPageResponse, error) {
	if req.Page < 1 {
		req.Page = 1
	}
	if req.Limit < 1 {
		req.Limit = 20
	}
	if req.Limit > 100 {
		req.Limit = 100
	}
	store := repository.NewStore(db)
	rows, total, err := store.QuerySystemEntryPage(ctx, req, time.Now().UTC())
	if err != nil {
		return dto.AdminEntryPageResponse{}, err
	}
	sources, _, err := store.ListSourcesByScope(ctx, dto.ScopeSystem, "")
	if err != nil {
		return dto.AdminEntryPageResponse{}, err
	}
	sourceNames := make(map[string]string, len(sources))
	for _, src := range sources {
		sourceNames[src.ID] = src.Name
	}
	items := make([]dto.EntryItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, entryToDTO(row, sourceNames[row.SourceID]))
	}
	return dto.AdminEntryPageResponse{
		Items: items,
		Total: total,
		Page:  req.Page,
		Limit: req.Limit,
	}, nil
}

// ReviewSystemEntry 在单一事务内更新系统知识条目的审核状态并写入强枚举审计日志。
func ReviewSystemEntry(ctx context.Context, db *gorm.DB, actor userprincipal.Actor, entryID, reviewStatus string) (dto.EntryItem, error) {
	if err := requireKnowledgeAdmin(actor); err != nil {
		return dto.EntryItem{}, err
	}
	status := strings.TrimSpace(reviewStatus)
	if status != dto.ReviewApproved && status != dto.ReviewPending && status != dto.ReviewRejected {
		return dto.EntryItem{}, kernel.BadRequest("审核状态无效")
	}
	store := repository.NewStore(db)
	item, found, err := store.GetEntryByID(ctx, strings.TrimSpace(entryID))
	if err != nil {
		return dto.EntryItem{}, err
	}
	if !found || item.Scope != dto.ScopeSystem {
		return dto.EntryItem{}, kernel.NotFound("系统知识条目不存在")
	}
	now := time.Now().UTC()
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.WithTx(tx).UpdateEntryFields(ctx, item.ID, map[string]any{
			"review_status": status,
			"updated_at":    now,
		}); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "knowledge.entry.review", string(audit.TargetTypeKnowledgeEntry), item.ID, "审核系统知识条目："+item.Title, map[string]any{
			"reviewStatus": status,
		})
	}); err != nil {
		return dto.EntryItem{}, err
	}
	item.ReviewStatus = status
	item.UpdatedAt = now
	srcName := ""
	if src, ok, _ := store.GetSourceByID(ctx, item.SourceID); ok && src != nil {
		srcName = src.Name
	}
	return entryToDTO(*item, srcName), nil
}

// CreateAdminEntry 在单一事务内由管理员新建一条系统知识条目（含按需创建默认自定义知识源）并写入强枚举审计日志。
func CreateAdminEntry(ctx context.Context, db *gorm.DB, actor userprincipal.Actor, req dto.AdminCreateEntryRequest) (dto.EntryItem, error) {
	if err := requireKnowledgeAdmin(actor); err != nil {
		return dto.EntryItem{}, err
	}
	title := strings.TrimSpace(req.Title)
	guidance := strings.TrimSpace(req.Guidance)
	if title == "" || guidance == "" {
		return dto.EntryItem{}, kernel.BadRequest("标题与指导内容均不能为空")
	}
	if utf8.RuneCountInString(guidance) > MaxEntryGuidanceRunes {
		return dto.EntryItem{}, kernel.BadRequest("正文不能超过 8000 字")
	}
	store := repository.NewStore(db)
	sourceID := strings.TrimSpace(req.SourceID)
	var srcName string
	var pendingSource *model.KnowledgeSource
	now := time.Now().UTC()
	if sourceID == "" {
		sourceID = "ks-admin-custom"
		srcName = "平台人工精编知识库"
		pendingSource = &model.KnowledgeSource{
			ID:          sourceID,
			Scope:       dto.ScopeSystem,
			Name:        srcName,
			Description: "管理员在后台直接录入和维护的系统级规则与行业规范",
			Domain:      "general",
			SourceType:  dto.SourceTypeManual,
			License:     "Internal",
			Status:      dto.StatusActive,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
	} else {
		src, found, err := store.GetSourceByID(ctx, sourceID)
		if err != nil {
			return dto.EntryItem{}, err
		}
		if !found || src.Scope != dto.ScopeSystem {
			return dto.EntryItem{}, kernel.BadRequest("指定的系统知识源不存在")
		}
		srcName = src.Name
	}

	reviewStatus := strings.TrimSpace(req.ReviewStatus)
	if reviewStatus != dto.ReviewPending && reviewStatus != dto.ReviewRejected {
		reviewStatus = dto.ReviewApproved
	}
	contentJSON := buildGuidanceContentJSON(guidance)
	entry := &model.KnowledgeEntry{
		ID:              newKnowledgeID("ke-sys"),
		SourceID:        sourceID,
		Scope:           dto.ScopeSystem,
		KnowledgeDomain: strings.TrimSpace(req.KnowledgeDomain),
		EntryType:       firstNonEmpty(req.EntryType, "general"),
		Title:           truncateRunes(title, 180),
		Summary:         truncateRunes(guidance, SummaryRuneLimit),
		ContentJSON:     contentJSON,
		Category:        firstNonEmpty(req.Category, "general"),
		PlatformsJSON:   encodeStringSlice(req.Platforms),
		TagsJSON:        encodeStringSlice(req.Tags),
		LanguagesJSON:   encodeStringSlice(req.Languages),
		RegionsJSON:     `[]`,
		StylesJSON:      `[]`,
		ImageTypesJSON:  `[]`,
		SourceURL:       strings.TrimSpace(req.SourceURL),
		TrustLevel:      firstNonEmpty(req.TrustLevel, dto.TrustFirstParty),
		ReviewStatus:    reviewStatus,
		VerifiedAt:      &now,
		ValidUntil:      req.ValidUntil,
		DedupHash:       computeDedupHash(sourceID, title, contentJSON),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStore := store.WithTx(tx)
		if pendingSource != nil {
			if _, found, err := txStore.GetSourceByID(ctx, pendingSource.ID); err != nil {
				return err
			} else if !found {
				if err := txStore.CreateSource(ctx, pendingSource); err != nil {
					return err
				}
			}
		}
		if err := txStore.CreateEntry(ctx, entry); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "knowledge.entry.create", string(audit.TargetTypeKnowledgeEntry), entry.ID, "新建系统知识条目："+entry.Title, map[string]any{
			"sourceId": entry.SourceID,
			"domain":   entry.KnowledgeDomain,
		})
	}); err != nil {
		return dto.EntryItem{}, err
	}
	return entryToDTO(*entry, srcName), nil
}

// UpdateAdminEntry 在单一事务内由管理员编辑系统知识条目并写入强枚举审计日志。
func UpdateAdminEntry(ctx context.Context, db *gorm.DB, actor userprincipal.Actor, entryID string, req dto.AdminUpdateEntryRequest) (dto.EntryItem, error) {
	if err := requireKnowledgeAdmin(actor); err != nil {
		return dto.EntryItem{}, err
	}
	store := repository.NewStore(db)
	item, found, err := store.GetEntryByID(ctx, strings.TrimSpace(entryID))
	if err != nil {
		return dto.EntryItem{}, err
	}
	if !found || item.Scope != dto.ScopeSystem {
		return dto.EntryItem{}, kernel.NotFound("系统知识条目不存在")
	}
	now := time.Now().UTC()
	fields := map[string]any{"updated_at": now}
	if req.KnowledgeDomain != nil {
		item.KnowledgeDomain = strings.TrimSpace(*req.KnowledgeDomain)
		fields["knowledge_domain"] = item.KnowledgeDomain
	}
	if req.EntryType != nil {
		item.EntryType = firstNonEmpty(*req.EntryType, "general")
		fields["entry_type"] = item.EntryType
	}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			return dto.EntryItem{}, kernel.BadRequest("标题不能为空")
		}
		item.Title = truncateRunes(title, 180)
		fields["title"] = item.Title
	}
	if req.Guidance != nil {
		guidance := strings.TrimSpace(*req.Guidance)
		if guidance == "" || utf8.RuneCountInString(guidance) > MaxEntryGuidanceRunes {
			return dto.EntryItem{}, kernel.BadRequest("正文必填且不超过 8000 字")
		}
		item.ContentJSON = buildGuidanceContentJSON(guidance)
		item.Summary = truncateRunes(guidance, SummaryRuneLimit)
		fields["content_json"] = item.ContentJSON
		fields["summary"] = item.Summary
	}
	if req.Category != nil {
		item.Category = firstNonEmpty(*req.Category, "general")
		fields["category"] = item.Category
	}
	if req.Platforms != nil {
		item.PlatformsJSON = encodeStringSlice(*req.Platforms)
		fields["platforms_json"] = item.PlatformsJSON
	}
	if req.Tags != nil {
		item.TagsJSON = encodeStringSlice(*req.Tags)
		fields["tags_json"] = item.TagsJSON
	}
	if req.Languages != nil {
		item.LanguagesJSON = encodeStringSlice(*req.Languages)
		fields["languages_json"] = item.LanguagesJSON
	}
	if req.SourceURL != nil {
		item.SourceURL = strings.TrimSpace(*req.SourceURL)
		fields["source_url"] = item.SourceURL
	}
	if req.TrustLevel != nil {
		item.TrustLevel = firstNonEmpty(*req.TrustLevel, dto.TrustFirstParty)
		fields["trust_level"] = item.TrustLevel
	}
	if req.ReviewStatus != nil {
		st := strings.TrimSpace(*req.ReviewStatus)
		if st != dto.ReviewApproved && st != dto.ReviewPending && st != dto.ReviewRejected {
			return dto.EntryItem{}, kernel.BadRequest("审核状态无效")
		}
		item.ReviewStatus = st
		fields["review_status"] = st
	}
	if req.ClearValidUntil {
		item.ValidUntil = nil
		fields["valid_until"] = nil
	} else if req.ValidUntil != nil {
		item.ValidUntil = req.ValidUntil
		fields["valid_until"] = req.ValidUntil
	}
	item.DedupHash = computeDedupHash(item.SourceID, item.Title, item.ContentJSON)
	fields["dedup_hash"] = item.DedupHash

	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.WithTx(tx).UpdateEntryFields(ctx, item.ID, fields); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "knowledge.entry.update", string(audit.TargetTypeKnowledgeEntry), item.ID, "编辑系统知识条目："+item.Title, map[string]any{
			"reviewStatus": item.ReviewStatus,
		})
	}); err != nil {
		return dto.EntryItem{}, err
	}
	srcName := ""
	if src, ok, _ := store.GetSourceByID(ctx, item.SourceID); ok && src != nil {
		srcName = src.Name
	}
	return entryToDTO(*item, srcName), nil
}

// DeleteAdminEntry 在单一事务内删除指定系统知识条目并写入强枚举审计日志。
func DeleteAdminEntry(ctx context.Context, db *gorm.DB, actor userprincipal.Actor, entryID string) error {
	if err := requireKnowledgeAdmin(actor); err != nil {
		return err
	}
	store := repository.NewStore(db)
	item, found, err := store.GetEntryByID(ctx, strings.TrimSpace(entryID))
	if err != nil {
		return err
	}
	if !found || item.Scope != dto.ScopeSystem {
		return kernel.NotFound("系统知识条目不存在")
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.WithTx(tx).DeleteEntry(ctx, item.ID); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "knowledge.entry.delete", string(audit.TargetTypeKnowledgeEntry), item.ID, "删除系统知识条目："+item.Title, nil)
	})
}

// BrowseAdminCategories 按层级钻取或中英文搜索 64,292 节点行业品类树及其细分创作方法。
func BrowseAdminCategories(req dto.AdminCategoryPageRequest) (dto.AdminCategoryPageResponse, error) {
	query := strings.TrimSpace(req.Query)
	if utf8.RuneCountInString(query) > 128 {
		return dto.AdminCategoryPageResponse{}, kernel.BadRequest("分类搜索词不能超过 128 字")
	}
	parent := strings.TrimSpace(req.Parent)
	if parent != "" {
		if _, ok := taxonomy.Lookup(parent); !ok {
			return dto.AdminCategoryPageResponse{}, kernel.NotFound("上级行业分类不存在")
		}
	}
	page := req.Page
	if page < 1 {
		page = 1
	}
	limit := req.Limit
	if limit < 1 {
		limit = 40
	}
	if limit > 100 {
		limit = 100
	}
	matches, total := taxonomy.Browse(parent, query, page, limit)
	nodes := make([]dto.CategoryMatch, 0, len(matches))
	for _, m := range matches {
		nodes = append(nodes, dto.CategoryMatch{
			Node:             toDTOCategoryNode(m.Node),
			Confidence:       m.Confidence,
			MethodAncestorID: m.MethodAncestorID,
			MethodScope:      m.MethodScope,
			Group:            m.Group,
			Playbook: dto.CategoryPlaybook{
				ID:         m.Playbook.ID,
				Group:      m.Playbook.Group,
				DesignKey:  m.Playbook.DesignKey,
				Scene:      m.Playbook.Scene,
				Focus:      m.Playbook.Focus,
				Typography: m.Playbook.Typography,
				Layout:     m.Playbook.Layout,
				Story:      m.Playbook.Story,
			},
		})
	}
	lineageRaw := taxonomy.Lineage(parent)
	lineage := make([]dto.CategoryNode, 0, len(lineageRaw))
	for _, item := range lineageRaw {
		lineage = append(lineage, toDTOCategoryNode(item))
	}
	cov := taxonomy.CoverageStats()
	return dto.AdminCategoryPageResponse{
		Nodes:   nodes,
		Total:   total,
		Page:    page,
		Limit:   limit,
		Lineage: lineage,
		Coverage: dto.CategoryCoverage{
			Source: dto.CategorySourceMeta{
				Version: cov.Source.Version,
				Commit:  cov.Source.Commit,
				URL:     cov.Source.URL,
				License: cov.Source.License,
				Nodes:   cov.Source.Nodes,
				Roots:   cov.Source.Roots,
				Leaves:  cov.Source.Leaves,
				Level2:  cov.Source.Level2,
			},
			IndustryMethods:      cov.IndustryMethods,
			SpecializedAncestors: cov.SpecializedAncestors,
			CoverageBoundary:     cov.CoverageBoundary,
		},
	}, nil
}

func toDTOCategoryNode(n taxonomy.Node) dto.CategoryNode {
	return dto.CategoryNode{
		ID:          n.ID,
		ParentID:    n.ParentID,
		RootID:      n.RootID,
		Name:        n.Name,
		NameEn:      n.NameEn,
		Path:        n.Path,
		PathEn:      n.PathEn,
		Depth:       n.Depth,
		Children:    n.Children,
		Descendants: n.Descendants,
	}
}
