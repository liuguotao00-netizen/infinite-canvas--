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
	"mfncanvas/internal/platform/kernel"
)

// ListUserSources 返回系统知识库可用状态与当前用户的私有知识集列表。
func ListUserSources(ctx context.Context, db *gorm.DB, userID string) (dto.UserSourcesResponse, error) {
	store := repository.NewStore(db)
	sysCount, err := store.CountActiveSystemEntries(ctx, time.Now().UTC())
	if err != nil {
		return dto.UserSourcesResponse{}, err
	}
	sources, counts, err := store.ListSourcesByScope(ctx, dto.ScopeUser, strings.TrimSpace(userID))
	if err != nil {
		return dto.UserSourcesResponse{}, err
	}
	items := make([]dto.SourceItem, 0, len(sources))
	for _, src := range sources {
		items = append(items, sourceToDTO(src, counts[src.ID]))
	}
	return dto.UserSourcesResponse{
		SystemAvailable: sysCount > 0,
		SystemCount:     sysCount,
		Items:           items,
	}, nil
}

// CreateUserSource 为当前用户新建私有知识库（受单用户上限约束）。
func CreateUserSource(ctx context.Context, db *gorm.DB, userID string, req dto.CreateUserSourceRequest) (dto.SourceItem, error) {
	uid := strings.TrimSpace(userID)
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return dto.SourceItem{}, kernel.BadRequest("知识库名称必填且不超过 80 字")
	}
	desc := strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(desc) > 240 {
		return dto.SourceItem{}, kernel.BadRequest("知识库描述不能超过 240 字")
	}
	store := repository.NewStore(db)
	count, err := store.CountUserSources(ctx, uid)
	if err != nil {
		return dto.SourceItem{}, err
	}
	if count >= MaxUserSourcesPerUser {
		return dto.SourceItem{}, kernel.Conflict("个人知识库数量已达上限（50 份）")
	}
	now := time.Now().UTC()
	src := &model.KnowledgeSource{
		ID:          newKnowledgeID("ks-user"),
		Scope:       dto.ScopeUser,
		OwnerUserID: uid,
		Name:        name,
		Description: desc,
		Domain:      normalizeUserDomain(req.Domain),
		SourceType:  dto.SourceTypeManual,
		Status:      dto.StatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := store.CreateSource(ctx, src); err != nil {
		return dto.SourceItem{}, err
	}
	return sourceToDTO(*src, 0), nil
}

// UpdateUserSource 更新用户私有知识库元信息或启停状态。
func UpdateUserSource(ctx context.Context, db *gorm.DB, userID, sourceID string, req dto.UpdateUserSourceRequest) (dto.SourceItem, error) {
	store := repository.NewStore(db)
	src, found, err := store.GetSourceByID(ctx, strings.TrimSpace(sourceID))
	if err != nil {
		return dto.SourceItem{}, err
	}
	if !found || src.Scope != dto.ScopeUser || src.OwnerUserID != strings.TrimSpace(userID) {
		return dto.SourceItem{}, kernel.NotFound("知识库不存在")
	}
	fields := map[string]any{"updated_at": time.Now().UTC()}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 {
			return dto.SourceItem{}, kernel.BadRequest("知识库名称必填且不超过 80 字")
		}
		fields["name"] = name
		src.Name = name
	}
	if req.Description != nil {
		desc := strings.TrimSpace(*req.Description)
		if utf8.RuneCountInString(desc) > 240 {
			return dto.SourceItem{}, kernel.BadRequest("知识库描述不能超过 240 字")
		}
		fields["description"] = desc
		src.Description = desc
	}
	if req.Domain != nil {
		dom := normalizeUserDomain(*req.Domain)
		fields["domain"] = dom
		src.Domain = dom
	}
	if req.Status != nil {
		st := strings.TrimSpace(*req.Status)
		if st != dto.StatusActive && st != dto.StatusDisabled {
			return dto.SourceItem{}, kernel.BadRequest("知识库状态无效")
		}
		fields["status"] = st
		src.Status = st
	}
	if _, err := store.UpdateSourceFields(ctx, src.ID, fields); err != nil {
		return dto.SourceItem{}, err
	}
	cnt, err := store.CountEntriesBySource(ctx, src.ID)
	if err != nil {
		return dto.SourceItem{}, err
	}
	return sourceToDTO(*src, cnt), nil
}

// DeleteUserSource 在单事务内物理删除用户私有知识库及其全部条目。
func DeleteUserSource(ctx context.Context, db *gorm.DB, userID, sourceID string) error {
	store := repository.NewStore(db)
	src, found, err := store.GetSourceByID(ctx, strings.TrimSpace(sourceID))
	if err != nil {
		return err
	}
	if !found || src.Scope != dto.ScopeUser || src.OwnerUserID != strings.TrimSpace(userID) {
		return kernel.NotFound("知识库不存在")
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.WithTx(tx).DeleteSourceWithEntries(ctx, src.ID)
	})
}

// ListUserSourceEntries 列出指定用户私有知识库下的全部卡片。
func ListUserSourceEntries(ctx context.Context, db *gorm.DB, userID, sourceID string) ([]dto.EntryItem, error) {
	store := repository.NewStore(db)
	src, found, err := store.GetSourceByID(ctx, strings.TrimSpace(sourceID))
	if err != nil {
		return nil, err
	}
	if !found || src.Scope != dto.ScopeUser || src.OwnerUserID != strings.TrimSpace(userID) {
		return nil, kernel.NotFound("知识库不存在")
	}
	rows, err := store.ListEntriesBySource(ctx, src.ID, MaxEntriesPerUserSource)
	if err != nil {
		return nil, err
	}
	out := make([]dto.EntryItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, entryToDTO(row, src.Name))
	}
	return out, nil
}

// CreateUserEntries 支持单条快添，或将 markdownText 按标题/空行自动拆分为多条结构化卡片。
func CreateUserEntries(ctx context.Context, db *gorm.DB, userID, sourceID string, req dto.CreateUserEntryRequest) ([]dto.EntryItem, error) {
	uid := strings.TrimSpace(userID)
	store := repository.NewStore(db)
	src, found, err := store.GetSourceByID(ctx, strings.TrimSpace(sourceID))
	if err != nil {
		return nil, err
	}
	if !found || src.Scope != dto.ScopeUser || src.OwnerUserID != uid {
		return nil, kernel.NotFound("知识库不存在")
	}

	type draftEntry struct {
		title   string
		content string
	}
	var drafts []draftEntry
	if md := strings.TrimSpace(req.MarkdownText); md != "" {
		for _, section := range splitMarkdownSections(md) {
			drafts = append(drafts, draftEntry{title: section.title, content: section.content})
		}
	} else {
		content := strings.TrimSpace(req.Content)
		title := strings.TrimSpace(req.Title)
		if content == "" && title == "" {
			return nil, kernel.BadRequest("请填写规则或事实内容")
		}
		if content == "" {
			content = title
		}
		if title == "" {
			title = truncateRunes(content, 24)
		}
		drafts = append(drafts, draftEntry{title: title, content: content})
	}
	if len(drafts) == 0 {
		return nil, kernel.BadRequest("未解析到有效知识条目")
	}

	existingCount, err := store.CountEntriesBySource(ctx, src.ID)
	if err != nil {
		return nil, err
	}
	if existingCount+int64(len(drafts)) > MaxEntriesPerUserSource {
		return nil, kernel.Conflict("单个知识库最多保存 500 条卡片")
	}

	now := time.Now().UTC()
	created := make([]model.KnowledgeEntry, 0, len(drafts))
	for _, draft := range drafts {
		if utf8.RuneCountInString(draft.content) > MaxEntryGuidanceRunes {
			return nil, kernel.BadRequest("单条知识正文不能超过 8000 字")
		}
		title := truncateRunes(draft.title, 120)
		contentJSON := buildGuidanceContentJSON(draft.content)
		item := model.KnowledgeEntry{
			ID:              newKnowledgeID("ke-user"),
			SourceID:        src.ID,
			Scope:           dto.ScopeUser,
			OwnerUserID:     uid,
			KnowledgeDomain: src.Domain,
			EntryType:       userEntryTypeForDomain(src.Domain),
			Title:           title,
			Summary:         truncateRunes(draft.content, SummaryRuneLimit),
			ContentJSON:     contentJSON,
			Category:        "general",
			PlatformsJSON:   encodeStringSlice(req.Platforms),
			TagsJSON:        encodeStringSlice(req.Tags),
			LanguagesJSON:   `["zh"]`,
			RegionsJSON:     `[]`,
			StylesJSON:      `[]`,
			ImageTypesJSON:  `[]`,
			TrustLevel:      dto.TrustUserPrivate,
			ReviewStatus:    dto.ReviewApproved,
			DedupHash:       computeDedupHash(src.ID, title, contentJSON),
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		created = append(created, item)
	}

	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStore := store.WithTx(tx)
		if _, err := txStore.InsertEntriesBatch(ctx, created); err != nil {
			return err
		}
		_, err := txStore.UpdateSourceFields(ctx, src.ID, map[string]any{"updated_at": now})
		return err
	}); err != nil {
		return nil, err
	}

	result := make([]dto.EntryItem, 0, len(created))
	for _, item := range created {
		result = append(result, entryToDTO(item, src.Name))
	}
	return result, nil
}

// UpdateUserEntry 更新用户私有知识卡片。
func UpdateUserEntry(ctx context.Context, db *gorm.DB, userID, entryID string, req dto.UpdateUserEntryRequest) (dto.EntryItem, error) {
	uid := strings.TrimSpace(userID)
	store := repository.NewStore(db)
	item, found, err := store.GetEntryByID(ctx, strings.TrimSpace(entryID))
	if err != nil {
		return dto.EntryItem{}, err
	}
	if !found || item.Scope != dto.ScopeUser || item.OwnerUserID != uid {
		return dto.EntryItem{}, kernel.NotFound("知识条目不存在")
	}
	now := time.Now().UTC()
	fields := map[string]any{"updated_at": now}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			return dto.EntryItem{}, kernel.BadRequest("条目标题不能为空")
		}
		item.Title = truncateRunes(title, 120)
		fields["title"] = item.Title
	}
	if req.Content != nil {
		content := strings.TrimSpace(*req.Content)
		if content == "" || utf8.RuneCountInString(content) > MaxEntryGuidanceRunes {
			return dto.EntryItem{}, kernel.BadRequest("正文必填且不超过 8000 字")
		}
		item.ContentJSON = buildGuidanceContentJSON(content)
		item.Summary = truncateRunes(content, SummaryRuneLimit)
		fields["content_json"] = item.ContentJSON
		fields["summary"] = item.Summary
	}
	if req.Tags != nil {
		item.TagsJSON = encodeStringSlice(*req.Tags)
		fields["tags_json"] = item.TagsJSON
	}
	if req.Platforms != nil {
		item.PlatformsJSON = encodeStringSlice(*req.Platforms)
		fields["platforms_json"] = item.PlatformsJSON
	}
	item.DedupHash = computeDedupHash(item.SourceID, item.Title, item.ContentJSON)
	fields["dedup_hash"] = item.DedupHash
	if _, err := store.UpdateEntryFields(ctx, item.ID, fields); err != nil {
		return dto.EntryItem{}, err
	}
	srcName := ""
	if src, ok, _ := store.GetSourceByID(ctx, item.SourceID); ok && src != nil {
		srcName = src.Name
	}
	return entryToDTO(*item, srcName), nil
}

// DeleteUserEntry 删除用户单条私有知识卡片。
func DeleteUserEntry(ctx context.Context, db *gorm.DB, userID, entryID string) error {
	store := repository.NewStore(db)
	item, found, err := store.GetEntryByID(ctx, strings.TrimSpace(entryID))
	if err != nil {
		return err
	}
	if !found || item.Scope != dto.ScopeUser || item.OwnerUserID != strings.TrimSpace(userID) {
		return kernel.NotFound("知识条目不存在")
	}
	_, err = store.DeleteEntry(ctx, item.ID)
	return err
}

func normalizeUserDomain(raw string) string {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "brand", "product_fact", "short_drama", "ecommerce", "custom":
		return strings.TrimSpace(strings.ToLower(raw))
	default:
		return "brand"
	}
}

func userEntryTypeForDomain(domain string) string {
	switch domain {
	case "brand":
		return "brand_guideline"
	case "product_fact":
		return "product_fact"
	case "short_drama":
		return "character_bible"
	default:
		return "brand_guideline"
	}
}

type mdSection struct {
	title   string
	content string
}

// splitMarkdownSections 按 Markdown 标题（# / ## / ###）或双换行拆分为结构化卡片。
func splitMarkdownSections(raw string) []mdSection {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var sections []mdSection
	var curTitle string
	var buf []string
	flush := func() {
		body := strings.TrimSpace(strings.Join(buf, "\n"))
		if body == "" {
			return
		}
		title := strings.TrimSpace(curTitle)
		if title == "" {
			title = truncateRunes(body, 24)
		}
		sections = append(sections, mdSection{title: title, content: body})
		curTitle = ""
		buf = nil
	}
	hasHeading := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			hasHeading = true
			flush()
			curTitle = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			continue
		}
		if !hasHeading && trimmed == "" && len(buf) > 0 {
			flush()
			continue
		}
		if trimmed != "" || len(buf) > 0 {
			buf = append(buf, line)
		}
	}
	flush()
	return sections
}
