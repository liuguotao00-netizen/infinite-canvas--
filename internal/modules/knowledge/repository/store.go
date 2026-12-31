// Package repository 提供 knowledge 模块的纯数据库访问层，所有查询严格透传 WithContext(ctx)。
package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/model"
)

// Store 封装 knowledge 两张表的全部持久化操作。
type Store struct {
	db *gorm.DB
}

func NewStore(db *gorm.DB) *Store {
	return &Store{db: db}
}

// WithTx 返回绑定指定事务连接的 Store，严禁在事务内回退外层连接池。
func (s *Store) WithTx(tx *gorm.DB) *Store {
	return &Store{db: tx}
}

// WithContext 返回绑定指定上下文的 Store，作为本仓储统一的 SQL 上下文绑定入口。
func (s *Store) WithContext(ctx context.Context) *Store {
	if s == nil || s.db == nil || ctx == nil {
		return s
	}
	return &Store{db: s.db.WithContext(ctx)}
}

func escapeLike(v string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
}

// HasBuiltinBundleHash 判断指定哈希的内置知识包是否已完成引导。
func (s *Store) HasBuiltinBundleHash(ctx context.Context, bundleHash string) (bool, error) {
	if strings.TrimSpace(bundleHash) == "" {
		return false, nil
	}
	var count int64
	err := s.WithContext(ctx).db.
		Model(&model.KnowledgeSource{}).
		Where("scope = ? AND source_type = ? AND bundle_hash = ?", dto.ScopeSystem, dto.SourceTypeBuiltin, bundleHash).
		Count(&count).Error
	return count > 0, err
}

// InsertSourcesBatch 幂等批量写入知识源（冲突跳过，绝不覆盖人工停用状态）。
func (s *Store) InsertSourcesBatch(ctx context.Context, sources []model.KnowledgeSource) (int64, error) {
	if len(sources) == 0 {
		return 0, nil
	}
	res := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(sources, 100)
	return res.RowsAffected, res.Error
}

// UpdateBuiltinSourceMeta 刷新内置源的版本与同步哈希，保留管理员的 status 开关。
func (s *Store) UpdateBuiltinSourceMeta(ctx context.Context, src model.KnowledgeSource) (int64, error) {
	res := s.db.WithContext(ctx).
		Model(&model.KnowledgeSource{}).
		Where("id = ? AND scope = ? AND source_type = ?", src.ID, dto.ScopeSystem, dto.SourceTypeBuiltin).
		Updates(map[string]any{
			"name":            src.Name,
			"description":     src.Description,
			"domain":          src.Domain,
			"repo_url":        src.RepoURL,
			"repository":      src.Repository,
			"commit_ref":      src.CommitRef,
			"license":         src.License,
			"license_text":    src.LicenseText,
			"version":         src.Version,
			"bundle_hash":     src.BundleHash,
			"last_synced_at":  src.LastSyncedAt,
			"duplicate_count": src.DuplicateCount,
			"updated_at":      src.UpdatedAt,
		})
	return res.RowsAffected, res.Error
}

// InsertEntriesBatch 幂等批量写入知识条目（按主键或去重哈希冲突跳过）。
func (s *Store) InsertEntriesBatch(ctx context.Context, entries []model.KnowledgeEntry) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	res := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(entries, 200)
	return res.RowsAffected, res.Error
}

// ListSourcesByScope 按作用域与归属用户列出知识源，并聚合各自条目计数。
func (s *Store) ListSourcesByScope(ctx context.Context, scope, ownerUserID string) ([]model.KnowledgeSource, map[string]int64, error) {
	var sources []model.KnowledgeSource
	q := s.db.WithContext(ctx).Where("scope = ?", scope)
	if scope == dto.ScopeUser {
		q = q.Where("owner_user_id = ?", ownerUserID)
	}
	if err := q.Order("updated_at DESC, name ASC").Find(&sources).Error; err != nil {
		return nil, nil, err
	}
	counts := make(map[string]int64, len(sources))
	if len(sources) == 0 {
		return sources, counts, nil
	}
	ids := make([]string, 0, len(sources))
	for _, src := range sources {
		ids = append(ids, src.ID)
	}
	var rows []struct {
		SourceID string
		Count    int64
	}
	if err := s.db.WithContext(ctx).
		Model(&model.KnowledgeEntry{}).
		Select("source_id, COUNT(*) AS count").
		Where("source_id IN ?", ids).
		Group("source_id").
		Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		counts[row.SourceID] = row.Count
	}
	return sources, counts, nil
}

// GetSourceByID 查询单条知识源。
func (s *Store) GetSourceByID(ctx context.Context, id string) (*model.KnowledgeSource, bool, error) {
	var src model.KnowledgeSource
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&src).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &src, true, nil
}

// CountUserSources 统计用户私有知识库总数。
func (s *Store) CountUserSources(ctx context.Context, userID string) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).
		Model(&model.KnowledgeSource{}).
		Where("scope = ? AND owner_user_id = ?", dto.ScopeUser, userID).
		Count(&count).Error
	return count, err
}

// CreateSource 新建知识源。
func (s *Store) CreateSource(ctx context.Context, src *model.KnowledgeSource) error {
	return s.db.WithContext(ctx).Create(src).Error
}

// UpdateSourceFields 更新知识源字段。
func (s *Store) UpdateSourceFields(ctx context.Context, id string, fields map[string]any) (int64, error) {
	res := s.db.WithContext(ctx).Model(&model.KnowledgeSource{}).Where("id = ?", id).Updates(fields)
	return res.RowsAffected, res.Error
}

// DeleteSourceWithEntries 删除指定知识源及其下全部条目（调用方必须在事务内执行）。
func (s *Store) DeleteSourceWithEntries(ctx context.Context, sourceID string) error {
	if err := s.db.WithContext(ctx).Where("source_id = ?", sourceID).Delete(&model.KnowledgeEntry{}).Error; err != nil {
		return err
	}
	return s.db.WithContext(ctx).Where("id = ?", sourceID).Delete(&model.KnowledgeSource{}).Error
}

// ListEntriesBySource 查询单个知识源下的条目。
func (s *Store) ListEntriesBySource(ctx context.Context, sourceID string, limit int) ([]model.KnowledgeEntry, error) {
	var items []model.KnowledgeEntry
	q := s.db.WithContext(ctx).Where("source_id = ?", sourceID).Order("updated_at DESC, id ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	err := q.Find(&items).Error
	return items, err
}

// CountEntriesBySource 统计单个知识源下的条目数。
func (s *Store) CountEntriesBySource(ctx context.Context, sourceID string) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).Where("source_id = ?", sourceID).Count(&count).Error
	return count, err
}

// GetEntryByID 按 ID 查询条目。
func (s *Store) GetEntryByID(ctx context.Context, id string) (*model.KnowledgeEntry, bool, error) {
	var item model.KnowledgeEntry
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &item, true, nil
}

// CreateEntry 创建单条知识条目。
func (s *Store) CreateEntry(ctx context.Context, item *model.KnowledgeEntry) error {
	return s.db.WithContext(ctx).Create(item).Error
}

// UpdateEntryFields 更新知识条目字段。
func (s *Store) UpdateEntryFields(ctx context.Context, id string, fields map[string]any) (int64, error) {
	res := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).Where("id = ?", id).Updates(fields)
	return res.RowsAffected, res.Error
}

// DeleteEntry 删除单条知识条目。
func (s *Store) DeleteEntry(ctx context.Context, id string) (int64, error) {
	res := s.db.WithContext(ctx).Where("id = ?", id).Delete(&model.KnowledgeEntry{})
	return res.RowsAffected, res.Error
}

// CountActiveSystemEntries 返回当前有效（来源启用 + 已审核 + 未过期）系统知识条数。
func (s *Store) CountActiveSystemEntries(ctx context.Context, now time.Time) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).
		Model(&model.KnowledgeEntry{}).
		Joins("JOIN knowledge_sources ks ON ks.id = knowledge_entries.source_id").
		Where("knowledge_entries.scope = ? AND ks.status = ? AND knowledge_entries.review_status = ? AND (knowledge_entries.valid_until IS NULL OR knowledge_entries.valid_until > ?)",
			dto.ScopeSystem, dto.StatusActive, dto.ReviewApproved, now).
		Count(&count).Error
	return count, err
}

// ListActiveUserSourcesByIDs 校验并读取用户拥有的已启用私有知识源。
func (s *Store) ListActiveUserSourcesByIDs(ctx context.Context, userID string, ids []string) ([]model.KnowledgeSource, error) {
	if strings.TrimSpace(userID) == "" || len(ids) == 0 {
		return nil, nil
	}
	var sources []model.KnowledgeSource
	err := s.db.WithContext(ctx).
		Where("scope = ? AND owner_user_id = ? AND status = ? AND id IN ?", dto.ScopeUser, userID, dto.StatusActive, ids).
		Find(&sources).Error
	return sources, err
}

// ListUserEntriesBySourceIDs 取出指定已授权私有知识源下的全部条目。
func (s *Store) ListUserEntriesBySourceIDs(ctx context.Context, userID string, sourceIDs []string, limit int) ([]model.KnowledgeEntry, error) {
	if strings.TrimSpace(userID) == "" || len(sourceIDs) == 0 {
		return nil, nil
	}
	var items []model.KnowledgeEntry
	q := s.db.WithContext(ctx).
		Where("scope = ? AND owner_user_id = ? AND source_id IN ? AND review_status = ?",
			dto.ScopeUser, userID, sourceIDs, dto.ReviewApproved).
		Order("updated_at DESC, id ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	err := q.Find(&items).Error
	return items, err
}

// FetchSystemCandidates 按硬过滤条件召回系统候选条目（非类目全量规则 + 按词/品类召回类目与专项规则）。
func (s *Store) FetchSystemCandidates(ctx context.Context, now time.Time, category string, terms []string) ([]model.KnowledgeEntry, map[string]string, error) {
	// 1. 读取所有启用中的系统来源名称映射，确保停用来源 100% 不参与召回。
	var activeSources []model.KnowledgeSource
	if err := s.db.WithContext(ctx).
		Where("scope = ? AND status = ?", dto.ScopeSystem, dto.StatusActive).
		Find(&activeSources).Error; err != nil {
		return nil, nil, err
	}
	if len(activeSources) == 0 {
		return nil, map[string]string{}, nil
	}
	sourceIDs := make([]string, 0, len(activeSources))
	sourceNames := make(map[string]string, len(activeSources))
	for _, src := range activeSources {
		sourceIDs = append(sourceIDs, src.ID)
		sourceNames[src.ID] = src.Name
	}

	base := func() *gorm.DB {
		return s.db.WithContext(ctx).
			Where("scope = ? AND source_id IN ? AND review_status = ? AND (valid_until IS NULL OR valid_until > ?)",
				dto.ScopeSystem, sourceIDs, dto.ReviewApproved, now)
	}

	// 2. 高价值核心规则条目（平台规范、KB01-KB10、视觉风格、社区精炼、短剧规范共 ~185 条）全量入池，
	// 显式排除海量 product_knowledge（6,500+ 条）与 taxonomy，杜绝核心规则被 LIMIT 截断。
	var coreEntries []model.KnowledgeEntry
	if err := base().
		Where("category <> ? AND entry_type <> ?", "taxonomy", "product_knowledge").
		Order("updated_at DESC, id ASC").
		Limit(500).
		Find(&coreEntries).Error; err != nil {
		return nil, nil, err
	}

	seen := make(map[string]bool, len(coreEntries)+120)
	result := make([]model.KnowledgeEntry, 0, len(coreEntries)+120)
	appendUnique := func(items []model.KnowledgeEntry) {
		for _, item := range items {
			if !seen[item.ID] {
				seen[item.ID] = true
				result = append(result, item)
			}
		}
	}
	appendUnique(coreEntries)

	// 3. 商品知识条目（entry_type = 'product_knowledge'）按关键词单条组合 OR 精准补召回，不挤占核心规则池。
	// （行业品类路由与细分视觉方法已由内存 taxonomy.Resolve 单源覆盖。）
	searchTerms := make([]string, 0, 4)
	for _, raw := range terms {
		t := strings.ToLower(strings.TrimSpace(raw))
		if len([]rune(t)) < 2 {
			continue
		}
		searchTerms = append(searchTerms, t)
		if len(searchTerms) >= 4 {
			break
		}
	}
	if len(searchTerms) > 0 {
		q := base().Where("entry_type = ?", "product_knowledge")
		if category != "" && category != "general" && category != "taxonomy" {
			q = q.Where("category = ?", category)
		}
		conds := make([]string, 0, len(searchTerms))
		args := make([]any, 0, len(searchTerms)*2)
		for _, term := range searchTerms {
			pattern := "%" + escapeLike(term) + "%"
			conds = append(conds, `(LOWER(title) LIKE ? ESCAPE '\' OR LOWER(summary) LIKE ? ESCAPE '\')`)
			args = append(args, pattern, pattern)
		}
		var productFound []model.KnowledgeEntry
		if err := q.Where("("+strings.Join(conds, " OR ")+")", args...).
			Order("updated_at DESC, id ASC").
			Limit(80).
			Find(&productFound).Error; err != nil {
			return nil, nil, err
		}
		appendUnique(productFound)
	}

	// 4. 若指定了非 general/非 taxonomy 的品类且核心与关键词召回尚未覆盖，补拉该品类最新记录。
	if category != "" && category != "general" && category != "taxonomy" {
		var catFound []model.KnowledgeEntry
		if err := base().Where("category = ?", category).Order("updated_at DESC, id ASC").Limit(40).Find(&catFound).Error; err != nil {
			return nil, nil, err
		}
		appendUnique(catFound)
	}
	return result, sourceNames, nil
}

// AdminStatsAggregates 聚合管理端知识库覆盖率与状态计数（仅统计系统知识库）。
type AdminStatsAggregates struct {
	Total            int64
	Approved         int64
	Pending          int64
	Rejected         int64
	Expired          int64
	CategoryCoverage map[string]int64
	DomainCoverage   map[string]int64
}

func (s *Store) AggregateSystemStats(ctx context.Context, now time.Time) (AdminStatsAggregates, error) {
	agg := AdminStatsAggregates{
		CategoryCoverage: map[string]int64{},
		DomainCoverage:   map[string]int64{},
	}
	if err := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).Where("scope = ?", dto.ScopeSystem).Count(&agg.Total).Error; err != nil {
		return agg, err
	}
	if err := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).
		Where("scope = ? AND review_status = ? AND (valid_until IS NULL OR valid_until > ?)", dto.ScopeSystem, dto.ReviewApproved, now).
		Count(&agg.Approved).Error; err != nil {
		return agg, err
	}
	var statusRows []struct {
		ReviewStatus string
		Count        int64
	}
	if err := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).
		Select("review_status, COUNT(*) AS count").
		Where("scope = ?", dto.ScopeSystem).
		Group("review_status").
		Scan(&statusRows).Error; err != nil {
		return agg, err
	}
	for _, row := range statusRows {
		switch row.ReviewStatus {
		case dto.ReviewPending:
			agg.Pending = row.Count
		case dto.ReviewRejected:
			agg.Rejected = row.Count
		}
	}
	if err := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).
		Where("scope = ? AND valid_until IS NOT NULL AND valid_until <= ?", dto.ScopeSystem, now).
		Count(&agg.Expired).Error; err != nil {
		return agg, err
	}
	var catRows []struct {
		Category string
		Count    int64
	}
	if err := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).
		Select("category, COUNT(*) AS count").
		Where("scope = ? AND review_status = ? AND (valid_until IS NULL OR valid_until > ?)", dto.ScopeSystem, dto.ReviewApproved, now).
		Group("category").
		Scan(&catRows).Error; err != nil {
		return agg, err
	}
	for _, row := range catRows {
		agg.CategoryCoverage[row.Category] = row.Count
	}
	var domainRows []struct {
		KnowledgeDomain string
		Count           int64
	}
	if err := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).
		Select("knowledge_domain, COUNT(*) AS count").
		Where("scope = ? AND review_status = ? AND (valid_until IS NULL OR valid_until > ?) AND knowledge_domain <> ''", dto.ScopeSystem, dto.ReviewApproved, now).
		Group("knowledge_domain").
		Scan(&domainRows).Error; err != nil {
		return agg, err
	}
	for _, row := range domainRows {
		agg.DomainCoverage[row.KnowledgeDomain] = row.Count
	}
	return agg, nil
}

// QuerySystemEntryPage 分页查询管理端系统知识条目。
func (s *Store) QuerySystemEntryPage(ctx context.Context, req dto.AdminEntryPageRequest, now time.Time) ([]model.KnowledgeEntry, int64, error) {
	q := s.db.WithContext(ctx).Model(&model.KnowledgeEntry{}).Where("scope = ?", dto.ScopeSystem)
	if kw := strings.TrimSpace(req.Keyword); kw != "" {
		like := "%" + escapeLike(strings.ToLower(kw)) + "%"
		q = q.Where("LOWER(title) LIKE ? OR LOWER(summary) LIKE ? OR LOWER(tags_json) LIKE ?", like, like, like)
	}
	if dom := strings.TrimSpace(req.Domain); dom != "" {
		q = q.Where("knowledge_domain = ?", dom)
	}
	if st := strings.TrimSpace(req.ReviewStatus); st != "" {
		q = q.Where("review_status = ?", st)
	}
	if sid := strings.TrimSpace(req.SourceID); sid != "" {
		q = q.Where("source_id = ?", sid)
	}
	if req.ExpiredOnly {
		q = q.Where("valid_until IS NOT NULL AND valid_until <= ?", now)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.KnowledgeEntry
	err := q.Order("updated_at DESC, id ASC").Offset((req.Page - 1) * req.Limit).Limit(req.Limit).Find(&items).Error
	return items, total, err
}

// ListActiveStyleEntries 查询当前活跃且已审核通过的系统视觉风格条目。
func (s *Store) ListActiveStyleEntries(ctx context.Context, now time.Time) ([]model.KnowledgeEntry, error) {
	var rows []model.KnowledgeEntry
	err := s.db.WithContext(ctx).
		Joins("JOIN knowledge_sources ks ON ks.id = knowledge_entries.source_id").
		Where("knowledge_entries.scope = ? AND ks.status = ? AND knowledge_entries.review_status = ? AND knowledge_entries.entry_type = ? AND (knowledge_entries.valid_until IS NULL OR knowledge_entries.valid_until > ?)",
			dto.ScopeSystem, dto.StatusActive, dto.ReviewApproved, "visual_style", now).
		Order("knowledge_entries.id ASC").
		Limit(60).
		Find(&rows).Error
	return rows, err
}

// DeleteUserKnowledgeTx 在调用方事务内级联删除指定用户的私有知识条目与私有知识源（供删号/注销使用），
// 严格限定 scope = 'user'，绝不影响系统内置知识库。
func (s *Store) DeleteUserKnowledgeTx(ctx context.Context, tx *gorm.DB, userID string) error {
	if tx == nil {
		return errors.New("删号清理私有知识库缺少事务连接")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Where("scope = ? AND owner_user_id = ?", dto.ScopeUser, userID).
		Delete(&model.KnowledgeEntry{}).Error; err != nil {
		return err
	}
	return scopedTx.Where("scope = ? AND owner_user_id = ?", dto.ScopeUser, userID).
		Delete(&model.KnowledgeSource{}).Error
}
