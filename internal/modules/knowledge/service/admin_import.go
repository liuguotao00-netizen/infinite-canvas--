package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/model"
	"mfncanvas/internal/modules/knowledge/repository"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

const (
	// MaxAdminImportBatchEntries 单次后台批量导入最多允许的条目数，防大包阻塞事务。
	MaxAdminImportBatchEntries = 500
	// MaxAdminImportContentBytes 单次导入文本最大字节数（2 MB）。
	MaxAdminImportContentBytes = 2 * 1024 * 1024
)

type rawImportEntry struct {
	Title           string         `json:"title"`
	Guidance        string         `json:"guidance"`
	Content         string         `json:"content"`
	Summary         string         `json:"summary"`
	ContentJSON     map[string]any `json:"contentJson"`
	KnowledgeDomain string         `json:"knowledgeDomain"`
	Domain          string         `json:"domain"`
	EntryType       string         `json:"entryType"`
	KnowledgeType   string         `json:"knowledgeType"`
	Category        string         `json:"category"`
	Platforms       []string       `json:"platforms"`
	Tags            []string       `json:"tags"`
	Languages       []string       `json:"languages"`
	SourceURL       string         `json:"sourceUrl"`
	License         string         `json:"license"`
	TrustLevel      string         `json:"trustLevel"`
	ReviewStatus    string         `json:"reviewStatus"`
	ValidUntil      *time.Time     `json:"validUntil"`
}

// ImportAdminEntries 支持管理端离线批量导入 JSON 或 Markdown 知识包（幂等去重、默认入待审核队列，并与建源及审计同事务提交）。
func ImportAdminEntries(ctx context.Context, db *gorm.DB, actor userprincipal.Actor, req dto.AdminImportEntriesRequest) (dto.AdminImportEntriesResponse, error) {
	if err := requireKnowledgeAdmin(actor); err != nil {
		return dto.AdminImportEntriesResponse{}, err
	}
	format := strings.TrimSpace(strings.ToLower(req.Format))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "markdown" {
		return dto.AdminImportEntriesResponse{}, kernel.BadRequest("导入格式仅支持 json 或 markdown")
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return dto.AdminImportEntriesResponse{}, kernel.BadRequest("导入内容不能为空")
	}
	if len(content) > MaxAdminImportContentBytes {
		return dto.AdminImportEntriesResponse{}, kernel.BadRequest("单次导入内容不能超过 2MB")
	}

	defaultReview := strings.TrimSpace(req.DefaultReviewStatus)
	if defaultReview == "" {
		defaultReview = dto.ReviewPending
	}
	if defaultReview != dto.ReviewApproved && defaultReview != dto.ReviewPending && defaultReview != dto.ReviewRejected {
		return dto.AdminImportEntriesResponse{}, kernel.BadRequest("默认审核状态无效")
	}
	defaultDomain := strings.TrimSpace(req.DefaultDomain)
	defaultType := firstNonEmpty(req.DefaultEntryType, "general")
	defaultCat := firstNonEmpty(req.DefaultCategory, "general")

	var rawItems []rawImportEntry
	switch format {
	case "json":
		parsed, err := parseJSONImportItems(content)
		if err != nil {
			return dto.AdminImportEntriesResponse{}, kernel.BadRequest("JSON 格式无效：" + err.Error())
		}
		rawItems = parsed
	case "markdown":
		for _, sec := range splitMarkdownSections(content) {
			rawItems = append(rawItems, rawImportEntry{
				Title:    sec.title,
				Guidance: sec.content,
			})
		}
	}
	if len(rawItems) == 0 {
		return dto.AdminImportEntriesResponse{}, kernel.BadRequest("未解析到可导入的知识条目")
	}
	if len(rawItems) > MaxAdminImportBatchEntries {
		return dto.AdminImportEntriesResponse{}, kernel.BadRequest(fmt.Sprintf("单次最多导入 %d 条，当前解析出 %d 条，请分批导入", MaxAdminImportBatchEntries, len(rawItems)))
	}

	store := repository.NewStore(db)
	now := time.Now().UTC()
	sourceID, sourceName, pendingSource, err := prepareAdminImportSource(ctx, store, req.SourceID, req.SourceName, now)
	if err != nil {
		return dto.AdminImportEntriesResponse{}, err
	}

	modelsToInsert := make([]model.KnowledgeEntry, 0, len(rawItems))
	var skipped int
	var itemErrors []string
	seenBatchHash := make(map[string]bool, len(rawItems))
	batchDup := 0

	for idx, raw := range rawItems {
		title := strings.TrimSpace(raw.Title)
		guidance := firstNonEmpty(raw.Guidance, raw.Content)
		contentJSONStr := ""
		if len(raw.ContentJSON) > 0 {
			if b, mErr := json.Marshal(raw.ContentJSON); mErr == nil {
				contentJSONStr = string(b)
				if guidance == "" {
					guidance = extractGuidanceFromContentJSON(contentJSONStr, raw.Summary)
				}
			}
		}
		if guidance == "" && title == "" {
			skipped++
			continue
		}
		if guidance == "" {
			guidance = title
		}
		if title == "" {
			title = truncateRunes(guidance, 32)
		}
		if utf8.RuneCountInString(guidance) > MaxEntryGuidanceRunes {
			skipped++
			itemErrors = append(itemErrors, fmt.Sprintf("第 %d 条「%s」正文超过 %d 字已跳过", idx+1, truncateRunes(title, 20), MaxEntryGuidanceRunes))
			continue
		}
		if contentJSONStr == "" {
			contentJSONStr = buildGuidanceContentJSON(guidance)
		}
		dedupHash := computeDedupHash(sourceID, title, contentJSONStr)
		if seenBatchHash[dedupHash] {
			batchDup++
			continue
		}
		seenBatchHash[dedupHash] = true

		reviewStatus := strings.TrimSpace(raw.ReviewStatus)
		if reviewStatus != dto.ReviewApproved && reviewStatus != dto.ReviewPending && reviewStatus != dto.ReviewRejected {
			reviewStatus = defaultReview
		}
		summary := strings.TrimSpace(raw.Summary)
		if summary == "" {
			summary = truncateRunes(guidance, SummaryRuneLimit)
		}
		modelsToInsert = append(modelsToInsert, model.KnowledgeEntry{
			ID:              newKnowledgeID("ke-imp"),
			SourceID:        sourceID,
			Scope:           dto.ScopeSystem,
			OwnerUserID:     "",
			KnowledgeDomain: firstNonEmpty(raw.KnowledgeDomain, raw.Domain, defaultDomain),
			EntryType:       firstNonEmpty(raw.EntryType, raw.KnowledgeType, defaultType),
			Title:           truncateRunes(title, 180),
			Summary:         summary,
			ContentJSON:     contentJSONStr,
			Category:        firstNonEmpty(raw.Category, defaultCat),
			PlatformsJSON:   encodeStringSlice(raw.Platforms),
			TagsJSON:        encodeStringSlice(raw.Tags),
			LanguagesJSON:   encodeStringSlice(raw.Languages),
			RegionsJSON:     `[]`,
			StylesJSON:      `[]`,
			ImageTypesJSON:  `[]`,
			SourceURL:       strings.TrimSpace(raw.SourceURL),
			License:         firstNonEmpty(raw.License, "Internal"),
			VerifiedAt:      &now,
			ValidUntil:      raw.ValidUntil,
			TrustLevel:      firstNonEmpty(raw.TrustLevel, dto.TrustReviewedCommunity),
			ReviewStatus:    reviewStatus,
			DedupHash:       dedupHash,
			CreatedAt:       now,
			UpdatedAt:       now,
		})
	}

	var inserted int64
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStore := store.WithTx(tx)
		if pendingSource != nil {
			if _, found, findErr := txStore.GetSourceByID(ctx, pendingSource.ID); findErr != nil {
				return findErr
			} else if !found {
				if createErr := txStore.CreateSource(ctx, pendingSource); createErr != nil {
					return createErr
				}
			}
		}
		n, insErr := txStore.InsertEntriesBatch(ctx, modelsToInsert)
		if insErr != nil {
			return insErr
		}
		inserted = n
		dbDup := len(modelsToInsert) - int(n)
		if _, updErr := txStore.UpdateSourceFields(ctx, sourceID, map[string]any{
			"last_synced_at":  now,
			"duplicate_count": batchDup + dbDup,
			"updated_at":      now,
		}); updErr != nil {
			return updErr
		}
		return audit.AppendAdminAudit(tx, actor.ID, "knowledge.entry.import", string(audit.TargetTypeKnowledgeSource), sourceID, "批量导入系统知识条目："+sourceName, map[string]any{
			"format":     req.Format,
			"imported":   int(n),
			"duplicates": batchDup + dbDup,
			"skipped":    skipped,
		})
	})
	if err != nil {
		return dto.AdminImportEntriesResponse{}, err
	}

	duplicates := batchDup + (len(modelsToInsert) - int(inserted))
	return dto.AdminImportEntriesResponse{
		SourceID:   sourceID,
		SourceName: sourceName,
		Imported:   int(inserted),
		Duplicates: duplicates,
		Skipped:    skipped,
		Errors:     itemErrors,
	}, nil
}

func prepareAdminImportSource(ctx context.Context, store *repository.Store, sourceID, sourceName string, now time.Time) (string, string, *model.KnowledgeSource, error) {
	cleanID := strings.TrimSpace(sourceID)
	if cleanID != "" {
		src, found, err := store.GetSourceByID(ctx, cleanID)
		if err != nil {
			return "", "", nil, err
		}
		if !found || src.Scope != dto.ScopeSystem {
			return "", "", nil, kernel.BadRequest("指定的目标系统知识源不存在")
		}
		return src.ID, src.Name, nil, nil
	}
	cleanName := strings.TrimSpace(sourceName)
	if cleanName != "" {
		if utf8.RuneCountInString(cleanName) > 80 {
			return "", "", nil, kernel.BadRequest("新知识源名称不能超过 80 字")
		}
		id := newKnowledgeID("ks-imp")
		src := &model.KnowledgeSource{
			ID:          id,
			Scope:       dto.ScopeSystem,
			Name:        cleanName,
			Description: "管理员离线批量导入的系统知识源",
			Domain:      "general",
			SourceType:  dto.SourceTypeManual,
			License:     "Internal",
			Status:      dto.StatusActive,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		return src.ID, src.Name, src, nil
	}
	const defaultCustomID = "ks-admin-custom"
	if src, found, err := store.GetSourceByID(ctx, defaultCustomID); err != nil {
		return "", "", nil, err
	} else if found {
		return src.ID, src.Name, nil, nil
	}
	src := &model.KnowledgeSource{
		ID:          defaultCustomID,
		Scope:       dto.ScopeSystem,
		Name:        "平台人工精编知识库",
		Description: "管理员在后台直接录入和离线批量导入的系统级规则与行业规范",
		Domain:      "general",
		SourceType:  dto.SourceTypeManual,
		License:     "Internal",
		Status:      dto.StatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	return src.ID, src.Name, src, nil
}

func parseJSONImportItems(content string) ([]rawImportEntry, error) {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "[") {
		var list []rawImportEntry
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var wrapper struct {
		Entries []rawImportEntry `json:"entries"`
		Items   []rawImportEntry `json:"items"`
	}
	if err := json.Unmarshal([]byte(trimmed), &wrapper); err != nil {
		return nil, err
	}
	if len(wrapper.Entries) > 0 {
		return wrapper.Entries, nil
	}
	if len(wrapper.Items) > 0 {
		return wrapper.Items, nil
	}
	// 也允许导入单个 JSON 对象
	var single rawImportEntry
	if err := json.Unmarshal([]byte(trimmed), &single); err == nil && (strings.TrimSpace(single.Title) != "" || strings.TrimSpace(single.Guidance) != "" || strings.TrimSpace(single.Content) != "") {
		return []rawImportEntry{single}, nil
	}
	return nil, nil
}
