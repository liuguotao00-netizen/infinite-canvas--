// Package service 实现 knowledge 模块的核心业务规则、幂等引导、确定性检索打分与治理逻辑。
package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/model"
)

const (
	// MaxUserSourcesPerUser 单用户最多可创建的私有知识库数量。
	MaxUserSourcesPerUser = 50
	// MaxEntriesPerUserSource 单份私有知识库最多可保存的卡片条数。
	MaxEntriesPerUserSource = 500
	// MaxEntryGuidanceRunes 单条正文最大字符数，避免异常大文本拖慢检索。
	MaxEntryGuidanceRunes = 8000
	// PromptGuidanceRuneLimit 返回给 Agent 模型的单条指导语最大字符数。
	PromptGuidanceRuneLimit = 320
	// SummaryRuneLimit 精简摘要最大字符数。
	SummaryRuneLimit = 160
)

func newKnowledgeID(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

func computeDedupHash(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		h.Write([]byte(strings.TrimSpace(part)))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func encodeStringSlice(items []string) string {
	clean := normalizeStringSlice(items)
	raw, err := json.Marshal(clean)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeStringSlice(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return []string{}
	}
	return normalizeStringSlice(out)
}

func normalizeStringSlice(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

func truncateRunes(text string, maxRunes int) string {
	trimmed := strings.TrimSpace(text)
	if maxRunes <= 0 || utf8.RuneCountInString(trimmed) <= maxRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

func extractGuidanceFromContentJSON(contentJSON, fallbackSummary string) string {
	var parsed struct {
		Guidance string `json:"guidance"`
		Summary  string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(contentJSON), &parsed); err == nil {
		if g := strings.TrimSpace(parsed.Guidance); g != "" {
			return g
		}
		if s := strings.TrimSpace(parsed.Summary); s != "" {
			return s
		}
	}
	return strings.TrimSpace(fallbackSummary)
}

func buildGuidanceContentJSON(guidance string) string {
	raw, err := json.Marshal(map[string]string{
		"guidance": strings.TrimSpace(guidance),
	})
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// DomainLabel 将内部领域码映射为面向用户的精简中文标签。
func DomainLabel(domain, entryType, scope string) string {
	if scope == dto.ScopeUser {
		switch strings.TrimSpace(domain) {
		case "brand":
			return "品牌规范"
		case "product_fact":
			return "商品事实"
		case "short_drama":
			return "短剧设定"
		default:
			return "我的知识库"
		}
	}
	switch strings.TrimSpace(domain) {
	case "KB01":
		return "商品行业"
	case "KB02":
		return "营销卖点"
	case "KB03":
		return "视觉风格"
	case "KB04":
		return "版式排版"
	case "KB05":
		return "商业文案"
	case "KB06":
		return "产品摄影"
	case "KB07":
		return "模特场景"
	case "KB08":
		return "平台规则"
	case "KB09":
		return "设计趋势"
	case "KB10":
		return "视觉质控"
	case "KB18", "KB19":
		return "行业品类"
	case "short_drama":
		return "短剧分镜"
	case "brand":
		return "品牌设计"
	}
	switch strings.TrimSpace(entryType) {
	case "platform_rule":
		return "平台规则"
	case "quality_rule":
		return "视觉质控"
	case "photography":
		return "产品摄影"
	case "visual_style":
		return "视觉风格"
	case "layout_pattern", "detail_page_pattern":
		return "版式排版"
	case "copywriting_pattern":
		return "商业文案"
	case "scene_pattern":
		return "场景构图"
	case "product_knowledge":
		return "商品类目"
	default:
		return "规范参考"
	}
}

func sourceToDTO(src model.KnowledgeSource, entryCount int64) dto.SourceItem {
	return dto.SourceItem{
		ID:             src.ID,
		Scope:          src.Scope,
		OwnerUserID:    src.OwnerUserID,
		Name:           src.Name,
		Description:    src.Description,
		Domain:         src.Domain,
		SourceType:     src.SourceType,
		RepoURL:        src.RepoURL,
		Repository:     src.Repository,
		CommitRef:      src.CommitRef,
		License:        src.License,
		LicenseText:    src.LicenseText,
		Version:        src.Version,
		Status:         src.Status,
		ErrorMessage:   src.ErrorMessage,
		LastSyncedAt:   src.LastSyncedAt,
		DuplicateCount: src.DuplicateCount,
		EntryCount:     entryCount,
		CreatedAt:      src.CreatedAt,
		UpdatedAt:      src.UpdatedAt,
	}
}

func entryToDTO(item model.KnowledgeEntry, sourceName string) dto.EntryItem {
	guidance := extractGuidanceFromContentJSON(item.ContentJSON, item.Summary)
	summary := strings.TrimSpace(item.Summary)
	if summary == "" {
		summary = truncateRunes(guidance, SummaryRuneLimit)
	}
	return dto.EntryItem{
		ID:              item.ID,
		SourceID:        item.SourceID,
		SourceName:      sourceName,
		Scope:           item.Scope,
		KnowledgeDomain: item.KnowledgeDomain,
		EntryType:       item.EntryType,
		Title:           item.Title,
		Summary:         summary,
		Guidance:        guidance,
		ContentJSON:     item.ContentJSON,
		Category:        item.Category,
		Platforms:       decodeStringSlice(item.PlatformsJSON),
		Tags:            decodeStringSlice(item.TagsJSON),
		Languages:       decodeStringSlice(item.LanguagesJSON),
		SourceURL:       item.SourceURL,
		SourceCommit:    item.SourceCommit,
		License:         item.License,
		Version:         item.Version,
		VerifiedAt:      item.VerifiedAt,
		ValidUntil:      item.ValidUntil,
		TrustLevel:      item.TrustLevel,
		ReviewStatus:    item.ReviewStatus,
		CreatedAt:       item.CreatedAt,
		UpdatedAt:       item.UpdatedAt,
	}
}
