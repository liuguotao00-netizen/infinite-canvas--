package agentadapters

import (
	"context"

	agentdto "mfncanvas/internal/modules/agent/dto"
	knowledgeapp "mfncanvas/internal/modules/knowledge/application"
	knowledgedto "mfncanvas/internal/modules/knowledge/dto"
)

// KnowledgeAdapter 将 knowledge 模块能力适配为 agent.KnowledgePort，保持 agent 模块零业务模块依赖。
type KnowledgeAdapter struct {
	Knowledge *knowledgeapp.Service
}

func (a KnowledgeAdapter) HasActiveSystemKnowledge(ctx context.Context) (bool, error) {
	if a.Knowledge == nil {
		return false, nil
	}
	res, err := a.Knowledge.ListUserSources(ctx, "")
	if err != nil {
		return false, err
	}
	return res.SystemAvailable, nil
}

func (a KnowledgeAdapter) ListUserKnowledgeSources(ctx context.Context, userID string) ([]agentdto.KnowledgeSourceSummary, error) {
	if a.Knowledge == nil {
		return nil, nil
	}
	res, err := a.Knowledge.ListUserSources(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]agentdto.KnowledgeSourceSummary, 0, len(res.Items))
	for _, item := range res.Items {
		if item.Status != knowledgedto.StatusActive {
			continue
		}
		out = append(out, agentdto.KnowledgeSourceSummary{
			ID:         item.ID,
			Name:       item.Name,
			Domain:     item.Domain,
			EntryCount: item.EntryCount,
		})
	}
	return out, nil
}

func (a KnowledgeAdapter) SearchKnowledge(ctx context.Context, req agentdto.KnowledgeSearchRequest) (agentdto.KnowledgeSearchResult, error) {
	if a.Knowledge == nil {
		return agentdto.KnowledgeSearchResult{}, nil
	}
	res, err := a.Knowledge.Search(ctx, knowledgedto.SearchInput{
		UserID:             req.UserID,
		Query:              req.Query,
		Domain:             req.Domain,
		Category:           req.Category,
		Platform:           req.Platform,
		Presets:            req.Presets,
		AutoSystem:         req.AutoSystem,
		PinnedSourceIDs:    req.PinnedSourceIDs,
		MentionedSourceIDs: req.MentionedSourceIDs,
		ExplicitSourceIDs:  req.ExplicitSourceIDs,
		Limit:              req.Limit,
	})
	if err != nil {
		return agentdto.KnowledgeSearchResult{}, err
	}
	hits := make([]agentdto.KnowledgeSearchHit, 0, len(res.Hits))
	for _, h := range res.Hits {
		hits = append(hits, agentdto.KnowledgeSearchHit{
			ID:              h.ID,
			SourceID:        h.SourceID,
			SourceName:      h.SourceName,
			Scope:           h.Scope,
			KnowledgeDomain: h.KnowledgeDomain,
			DomainLabel:     h.DomainLabel,
			EntryType:       h.EntryType,
			Title:           h.Title,
			Guidance:        h.Guidance,
			Summary:         h.Summary,
			Category:        h.Category,
			Platforms:       h.Platforms,
			TrustLevel:      h.TrustLevel,
		})
	}
	evidence := make([]agentdto.KnowledgeEvidenceItem, 0, len(res.Evidence))
	for _, ev := range res.Evidence {
		evidence = append(evidence, agentdto.KnowledgeEvidenceItem{
			ID:              ev.ID,
			Title:           ev.Title,
			Scope:           ev.Scope,
			SourceName:      ev.SourceName,
			KnowledgeDomain: ev.KnowledgeDomain,
			DomainLabel:     ev.DomainLabel,
			EntryType:       ev.EntryType,
			Summary:         ev.Summary,
			TrustLevel:      ev.TrustLevel,
		})
	}
	return agentdto.KnowledgeSearchResult{
		Hits:     hits,
		Evidence: evidence,
		Total:    res.Total,
	}, nil
}
