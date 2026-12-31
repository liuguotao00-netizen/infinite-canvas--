package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/shared/anchorcard"
)

// executeAnchorCardSearch 检索当前用户的跨画布角色卡库与商品卡库（支持按 cardId 精确读取单卡详情）。
func (r *Registry) executeAnchorCardSearch(ctx context.Context, execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	if r.deps.anchorCards == nil {
		return map[string]any{
			"ok": false, "code": "anchor_cards_unavailable", "message": "角色卡/商品卡库能力未配置",
			"errorClass": "upstream_failure", "retryable": false, "requiredAction": "report_to_user",
		}, false, nil
	}
	kind := stringArg(args, "kind")
	if kind != "character" && kind != "product" && kind != "all" {
		return errorResult("invalid_arguments", "kind 必须是 character、product 或 all"), false, nil
	}
	cardID := stringArg(args, "cardId")
	if cardID != "" {
		if kind == "all" {
			// 允许 all + cardId 按前缀自动推断类型，未命中前缀时依次尝试角色卡和商品卡。
			if strings.HasPrefix(cardID, "pcard_") {
				kind = "product"
			} else if strings.HasPrefix(cardID, "ccard_") {
				kind = "character"
			}
		}
		if kind == "all" {
			if rec, err := r.deps.anchorCards.GetCard(ctx, execCtx.UserID, "character", cardID); err == nil {
				return map[string]any{"ok": true, "card": formatAnchorCardRecord(rec, true)}, false, nil
			}
			if rec, err := r.deps.anchorCards.GetCard(ctx, execCtx.UserID, "product", cardID); err == nil {
				return map[string]any{"ok": true, "card": formatAnchorCardRecord(rec, true)}, false, nil
			}
			return map[string]any{
				"ok": false, "code": "card_not_found", "message": "未找到指定的角色卡或商品卡：" + cardID,
				"errorClass": "state_conflict", "retryable": false, "requiredAction": "reread_canvas",
			}, false, nil
		}
		rec, err := r.deps.anchorCards.GetCard(ctx, execCtx.UserID, kind, cardID)
		if err != nil {
			return map[string]any{
				"ok": false, "code": "card_not_found", "message": err.Error(),
				"errorClass": "state_conflict", "retryable": false, "requiredAction": "reread_canvas",
			}, false, nil
		}
		return map[string]any{"ok": true, "card": formatAnchorCardRecord(rec, true)}, false, nil
	}

	limit, _ := intArg(args, "limit")
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	res, err := r.deps.anchorCards.SearchCards(ctx, agentdto.AnchorCardSearchRequest{
		UserID: execCtx.UserID,
		Kind:   kind,
		Query:  stringArg(args, "query"),
		Limit:  limit,
	})
	if err != nil {
		return map[string]any{
			"ok": false, "code": "anchor_card_search_failed", "message": err.Error(),
			"errorClass": "upstream_failure", "retryable": true, "requiredAction": "retry",
		}, false, nil
	}
	items := make([]map[string]any, 0, len(res.Items))
	for _, rec := range res.Items {
		items = append(items, formatAnchorCardRecord(rec, false))
	}
	return map[string]any{
		"ok":    true,
		"kind":  kind,
		"items": items,
		"total": res.Total,
	}, false, nil
}

// placeAnchorCard 将跨画布卡库中的已有角色卡或商品卡放置到当前画布（按 sourceNodeIds 就近无重叠落位，不创建入边）。
func (r *Registry) placeAnchorCard(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	if r.deps.anchorCards == nil {
		return map[string]any{
			"ok": false, "code": "anchor_cards_unavailable", "message": "角色卡/商品卡库能力未配置",
			"errorClass": "upstream_failure", "retryable": false, "requiredAction": "report_to_user",
		}, false, nil
	}
	kind := stringArg(args, "kind")
	if kind != "character" && kind != "product" {
		return errorResult("invalid_arguments", "kind 必须是 character 或 product"), false, nil
	}
	cardID := stringArg(args, "cardId")
	if cardID == "" {
		return errorResult("invalid_arguments", "cardId 不能为空"), false, nil
	}
	record, err := r.deps.anchorCards.GetCard(execCtx.Ctx, execCtx.UserID, kind, cardID)
	if err != nil {
		return map[string]any{
			"ok": false, "code": "card_not_found", "message": err.Error(),
			"errorClass": "state_conflict", "retryable": false, "requiredAction": "reread_canvas",
		}, false, nil
	}

	sourceIDs := stringListArg(args, "sourceNodeIds")
	selectedOutfitID := stringArg(args, "selectedOutfitId")
	activeImageIDs := stringListArg(args, "activeImageIds")

	var rawDef map[string]any
	if len(record.Definition) > 0 {
		_ = json.Unmarshal(record.Definition, &rawDef)
	}
	if rawDef == nil {
		rawDef = map[string]any{}
	}

	var title string
	var metadata map[string]any
	if kind == "character" {
		card := anchorcard.ParseCharacterCardFromMap(rawDef)
		if card.Name == "" {
			card.Name = record.Name
		}
		if card.Role == "" {
			card.Role = record.Role
		}
		if card.VoiceID == "" {
			card.VoiceID = record.VoiceID
		}
		if selectedOutfitID != "" {
			found := false
			for _, o := range card.Outfits {
				if o.ID == selectedOutfitID {
					found = true
					break
				}
			}
			if !found {
				return errorResult("invalid_arguments", fmt.Sprintf("角色卡 %s 不存在服装造型 %s", cardID, selectedOutfitID)), false, nil
			}
			card.SelectedOutfitID = selectedOutfitID
		} else if card.SelectedOutfitID == "" && record.SelectedOutfit != "" {
			card.SelectedOutfitID = record.SelectedOutfit
		}
		card = anchorcard.NormalizeCharacterCard(card)
		title = card.Name
		if title == "" {
			title = "角色卡"
		}
		metadata = map[string]any{
			"characterCard":      anchorcard.CharacterToMap(card),
			"sourceCardId":       record.ID,
			"sourceCardRevision": record.Revision,
			"cardSyncPolicy":     "pinned",
			"content":            anchorcard.BuildCharacterSummary(card),
			"status":             "idle",
		}
	} else {
		card := anchorcard.ParseProductCardFromMap(rawDef)
		if card.Name == "" {
			card.Name = record.Name
		}
		explicitActive := false
		if len(activeImageIDs) > 0 {
			card.ActiveImageIds = activeImageIDs
			explicitActive = true
		}
		card = anchorcard.NormalizeProductCard(card, explicitActive || len(card.ActiveImageIds) > 0)
		title = card.Name
		if title == "" {
			title = "商品卡"
		}
		metadata = map[string]any{
			"productCard":        anchorcard.ProductToMap(card),
			"sourceCardId":       record.ID,
			"sourceCardRevision": record.Revision,
			"cardSyncPolicy":     "pinned",
			"content":            anchorcard.BuildProductSummary(card),
			"status":             "idle",
		}
	}

	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		for _, sid := range sourceIDs {
			if findNode(project.Nodes, sid) == nil {
				return writeOutcome{}, fmt.Errorf("找不到参考节点 %s", sid)
			}
		}
		size := agentservice.NodeSize(kind)
		center := agentservice.NextNodeCenter(layoutNodes(project.Nodes), sourceIDs, kind, &size, canvasCenterFromProjectRaw(project))
		nodeID := newID(kind)
		node := map[string]any{
			"id":       nodeID,
			"type":     kind,
			"title":    title,
			"position": map[string]any{"x": center.X - size.Width/2, "y": center.Y - size.Height/2},
			"width":    size.Width,
			"height":   size.Height,
			"metadata": metadata,
		}
		return writeOutcome{
			ops:     []map[string]any{{"type": "create_node", "node": node}},
			nodeIDs: []string{nodeID},
			result: map[string]any{
				"ok":                 true,
				"nodeId":             nodeID,
				"type":               kind,
				"title":              title,
				"sourceCardId":       record.ID,
				"sourceCardRevision": record.Revision,
				"node":               nodeDetailSummary(node),
			},
		}, nil
	})
}

func formatAnchorCardRecord(rec agentdto.AnchorCardRecord, includeFull bool) map[string]any {
	out := map[string]any{
		"cardId":   rec.ID,
		"kind":     rec.Kind,
		"name":     rec.Name,
		"revision": rec.Revision,
	}
	if rec.CoverStorageKey != "" {
		out["hasCover"] = true
	}
	var rawDef map[string]any
	if len(rec.Definition) > 0 {
		_ = json.Unmarshal(rec.Definition, &rawDef)
	}
	if rec.Kind == "character" {
		card := anchorcard.ParseCharacterCardFromMap(rawDef)
		if card.Name == "" {
			card.Name = rec.Name
		}
		if rec.Role != "" {
			out["role"] = rec.Role
		}
		out["selectedOutfitId"] = card.SelectedOutfitID
		out["outfitCount"] = len(card.Outfits)
		out["hasVoiceSample"] = card.VoiceSampleResourceKey != "" || card.VoiceSampleURL != ""
		out["summary"] = anchorcard.BuildCharacterSummary(card)
		if includeFull {
			out["definition"] = anchorcard.CharacterToMap(card)
		}
	} else {
		card := anchorcard.ParseProductCardFromMap(rawDef)
		if card.Name == "" {
			card.Name = rec.Name
		}
		out["imageCount"] = len(card.Images)
		out["activeImageCount"] = len(anchorcard.ActiveImagesFromProduct(card))
		out["summary"] = anchorcard.BuildProductSummary(card)
		if includeFull {
			out["definition"] = anchorcard.ProductToMap(card)
		}
	}
	return out
}
