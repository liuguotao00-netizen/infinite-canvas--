package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/bundle"
	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/model"
	"mfncanvas/internal/modules/knowledge/repository"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/shared/userprincipal"
)

// ResyncBuiltinKnowledge 由管理员手动补齐内置离线知识包，并在同一事务内原子记录强枚举审计日志。
func ResyncBuiltinKnowledge(ctx context.Context, db *gorm.DB, actor userprincipal.Actor) (dto.BootstrapSummary, error) {
	if err := requireKnowledgeAdmin(actor); err != nil {
		return dto.BootstrapSummary{}, err
	}
	return ensureBuiltinKnowledgeInternal(ctx, db, true, &actor)
}

// EnsureBuiltinKnowledge 幂等引导内嵌 MIT 离线知识包到 PostgreSQL。
// 若相同 bundleHash 已存在且 force=false 则直接跳过；升级时只插入缺失条目并刷新源元信息，
// 绝不覆盖管理员已设置的知识源停用状态（status）或条目审核状态（review_status）。
func EnsureBuiltinKnowledge(ctx context.Context, db *gorm.DB, force bool) (dto.BootstrapSummary, error) {
	return ensureBuiltinKnowledgeInternal(ctx, db, force, nil)
}

func ensureBuiltinKnowledgeInternal(ctx context.Context, db *gorm.DB, force bool, actor *userprincipal.Actor) (dto.BootstrapSummary, error) {
	manifest, err := bundle.LoadManifest()
	if err != nil {
		return dto.BootstrapSummary{}, err
	}
	store := repository.NewStore(db)
	if !force {
		synced, checkErr := store.HasBuiltinBundleHash(ctx, manifest.BundleHash)
		if checkErr != nil {
			return dto.BootstrapSummary{}, checkErr
		}
		if synced {
			return dto.BootstrapSummary{
				BundleHash: manifest.BundleHash,
				Skipped:    true,
			}, nil
		}
	}

	payload, _, err := bundle.LoadPayload()
	if err != nil {
		return dto.BootstrapSummary{}, err
	}

	now := time.Now().UTC()
	sourceModels := make([]model.KnowledgeSource, 0, len(payload.Sources))
	for _, raw := range payload.Sources {
		syncedAt := parseFlexibleTime(raw.LastSyncedAt)
		if syncedAt == nil {
			syncedAt = &now
		}
		status := strings.TrimSpace(raw.Status)
		if status != dto.StatusDisabled {
			status = dto.StatusActive
		}
		sourceModels = append(sourceModels, model.KnowledgeSource{
			ID:             strings.TrimSpace(raw.ID),
			Scope:          dto.ScopeSystem,
			OwnerUserID:    "",
			Name:           strings.TrimSpace(raw.Name),
			Description:    strings.TrimSpace(raw.Description),
			Domain:         firstNonEmpty(raw.Domain, "ecommerce"),
			SourceType:     dto.SourceTypeBuiltin,
			RepoURL:        strings.TrimSpace(raw.RepoURL),
			Repository:     strings.TrimSpace(raw.Repository),
			CommitRef:      strings.TrimSpace(raw.CommitRef),
			License:        firstNonEmpty(raw.License, "MIT"),
			LicenseText:    strings.TrimSpace(raw.LicenseText),
			Version:        strings.TrimSpace(raw.Version),
			Status:         status,
			BundleHash:     manifest.BundleHash,
			LastSyncedAt:   syncedAt,
			DuplicateCount: raw.DuplicateCount,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
	}

	entryModels := make([]model.KnowledgeEntry, 0, len(payload.Entries))
	for _, raw := range payload.Entries {
		contentBytes, marshalErr := json.Marshal(raw.ContentJSON)
		if marshalErr != nil {
			return dto.BootstrapSummary{}, fmt.Errorf("marshal entry %s content_json: %w", raw.ID, marshalErr)
		}
		contentStr := string(contentBytes)
		summary := strings.TrimSpace(raw.Summary)
		if summary == "" {
			summary = truncateRunes(extractGuidanceFromContentJSON(contentStr, ""), SummaryRuneLimit)
		}
		reviewStatus := strings.TrimSpace(raw.ReviewStatus)
		if reviewStatus != dto.ReviewPending && reviewStatus != dto.ReviewRejected {
			reviewStatus = dto.ReviewApproved
		}
		entryModels = append(entryModels, model.KnowledgeEntry{
			ID:              strings.TrimSpace(raw.ID),
			SourceID:        strings.TrimSpace(raw.SourceID),
			Scope:           dto.ScopeSystem,
			OwnerUserID:     "",
			KnowledgeDomain: strings.TrimSpace(raw.KnowledgeDomain),
			EntryType:       firstNonEmpty(raw.EntryType, "general"),
			Title:           strings.TrimSpace(raw.Title),
			Summary:         summary,
			ContentJSON:     contentStr,
			Category:        firstNonEmpty(raw.Category, "general"),
			PlatformsJSON:   encodeStringSlice(raw.Platforms),
			TagsJSON:        encodeStringSlice(raw.Tags),
			LanguagesJSON:   encodeStringSlice(raw.Languages),
			RegionsJSON:     encodeStringSlice(raw.Regions),
			StylesJSON:      encodeStringSlice(raw.Styles),
			ImageTypesJSON:  encodeStringSlice(raw.ImageTypes),
			SourceURL:       strings.TrimSpace(raw.SourceURL),
			SourceCommit:    strings.TrimSpace(raw.SourceCommit),
			License:         firstNonEmpty(raw.License, "MIT"),
			Version:         strings.TrimSpace(raw.Version),
			VerifiedAt:      parseFlexibleTime(raw.VerifiedAt),
			ValidUntil:      parseFlexibleTime(raw.ValidUntil),
			TrustLevel:      firstNonEmpty(raw.TrustLevel, dto.TrustFirstParty),
			ReviewStatus:    reviewStatus,
			DedupHash:       firstNonEmpty(raw.DedupHash, computeDedupHash(raw.SourceID, raw.Title, contentStr)),
			CreatedAt:       now,
			UpdatedAt:       now,
		})
	}

	summary := dto.BootstrapSummary{BundleHash: manifest.BundleHash}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStore := store.WithTx(tx)
		insertedSources, insertSrcErr := txStore.InsertSourcesBatch(ctx, sourceModels)
		if insertSrcErr != nil {
			return insertSrcErr
		}
		summary.SourcesInserted = insertedSources
		// 刷新已存在内置源的版本元信息与 bundle_hash，严格保留管理员启停状态。
		for _, src := range sourceModels {
			updated, updErr := txStore.UpdateBuiltinSourceMeta(ctx, src)
			if updErr != nil {
				return updErr
			}
			summary.SourcesUpdated += updated
		}
		insertedEntries, insertEntErr := txStore.InsertEntriesBatch(ctx, entryModels)
		if insertEntErr != nil {
			return insertEntErr
		}
		summary.EntriesInserted = insertedEntries
		if actor != nil {
			return audit.AppendAdminAudit(tx, actor.ID, "knowledge.bundle.resync", string(audit.TargetTypeKnowledgeSource), "builtin", "手动补齐内置知识库离线包", map[string]any{
				"bundleHash":      summary.BundleHash,
				"sourcesInserted": summary.SourcesInserted,
				"entriesInserted": summary.EntriesInserted,
			})
		}
		return nil
	})
	if err != nil {
		return dto.BootstrapSummary{}, err
	}
	return summary, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseFlexibleTime(raw string) *time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			utc := parsed.UTC()
			return &utc
		}
	}
	return nil
}
