package tools

import (
	"context"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// knowledgeSearch 执行知识库按需检索，合并 Run 级知识边界与模型传入的过滤参数。
func (r *Registry) knowledgeSearch(ctx context.Context, execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	if r.deps.knowledge == nil {
		return map[string]any{
			"ok":       true,
			"query":    stringArg(args, "query"),
			"hits":     []agentdto.KnowledgeSearchHit{},
			"evidence": []agentdto.KnowledgeEvidenceItem{},
			"total":    0,
		}, false, nil
	}
	query := strings.TrimSpace(stringArg(args, "query"))
	if query == "" {
		return errorResult("invalid_arguments", "knowledge_search 缺少 query 检索关键词"), false, nil
	}
	limit := 6
	if v, ok := intArg(args, "limit"); ok && v > 0 {
		limit = v
	}
	if limit > 10 {
		limit = 10
	}
	req := agentdto.KnowledgeSearchRequest{
		UserID:             execCtx.UserID,
		Query:              query,
		Domain:             strings.TrimSpace(stringArg(args, "domain")),
		Category:           strings.TrimSpace(stringArg(args, "category")),
		Platform:           strings.TrimSpace(stringArg(args, "platform")),
		Preset:             execCtx.KnowledgePreset,
		AutoSystem:         execCtx.KnowledgeAutoSystem,
		PinnedSourceIDs:    execCtx.KnowledgePinnedIDs,
		MentionedSourceIDs: execCtx.KnowledgeMentionedIDs,
		ExplicitSourceIDs:  extractStringSliceArg(args, "sourceIds"),
		Limit:              limit,
	}
	res, err := r.deps.knowledge.SearchKnowledge(ctx, req)
	if err != nil {
		return map[string]any{
			"ok":         false,
			"code":       "knowledge_search_failed",
			"message":    "知识库检索失败，请稍后重试",
			"errorClass": "transient_error",
			"retryable":  true,
		}, false, nil
	}
	return map[string]any{
		"ok":       true,
		"query":    query,
		"hits":     res.Hits,
		"evidence": res.Evidence,
		"total":    res.Total,
	}, false, nil
}

func extractStringSliceArg(args map[string]any, key string) []string {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
		return out
	default:
		return nil
	}
}
