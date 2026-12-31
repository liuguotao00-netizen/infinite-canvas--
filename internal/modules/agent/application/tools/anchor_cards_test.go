package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/shared/adcompliance"
)

type stubAnchorCardPort struct {
	cards        map[string]agentdto.AnchorCardRecord
	verifyErr    error
	voiceInfo    agentdto.AnchorVoiceInfo
	saveCharHits int
	saveProdHits int
	lastCharReq  agentdto.SaveAnchorCharacterCardRequest
	lastProdReq  agentdto.SaveAnchorProductCardRequest
}

func newStubAnchorCardPort() *stubAnchorCardPort {
	return &stubAnchorCardPort{cards: map[string]agentdto.AnchorCardRecord{}}
}

func (s *stubAnchorCardPort) SearchCards(_ context.Context, req agentdto.AnchorCardSearchRequest) (agentdto.AnchorCardSearchResult, error) {
	items := make([]agentdto.AnchorCardRecord, 0, len(s.cards))
	for _, rec := range s.cards {
		if req.Kind != "all" && rec.Kind != req.Kind {
			continue
		}
		if req.Query != "" && !strings.Contains(rec.Name, req.Query) {
			continue
		}
		items = append(items, rec)
	}
	return agentdto.AnchorCardSearchResult{Items: items, Total: len(items)}, nil
}

func (s *stubAnchorCardPort) GetCard(_ context.Context, _, kind, cardID string) (agentdto.AnchorCardRecord, error) {
	rec, ok := s.cards[cardID]
	if !ok || (kind != "" && rec.Kind != kind) {
		return agentdto.AnchorCardRecord{}, errors.New("卡片不存在")
	}
	return rec, nil
}

func (s *stubAnchorCardPort) VerifyMediaResources(_ context.Context, _ string, _ []agentdto.AnchorMediaResourceCheck) error {
	return s.verifyErr
}

func (s *stubAnchorCardPort) ResolveUserVoice(_ context.Context, _, voiceID string) (agentdto.AnchorVoiceInfo, error) {
	if s.voiceInfo.VoiceID == "" || (s.voiceInfo.VoiceID != voiceID) {
		return agentdto.AnchorVoiceInfo{}, errors.New("音色不存在")
	}
	return s.voiceInfo, nil
}

func (s *stubAnchorCardPort) SaveCharacterCard(_ context.Context, req agentdto.SaveAnchorCharacterCardRequest) (agentdto.AnchorCardRecord, error) {
	s.saveCharHits++
	s.lastCharReq = req
	rev := 1
	if !req.Create {
		rev = req.ExpectedRevision + 1
	}
	rec := agentdto.AnchorCardRecord{
		ID: req.CardID, Kind: "character", Name: req.Name, Role: req.Role,
		SelectedOutfit: req.SelectedOutfitID, VoiceID: req.VoiceID,
		CoverStorageKey: req.CoverStorageKey,
		Revision:        rev, Definition: req.Definition,
	}
	s.cards[rec.ID] = rec
	return rec, nil
}

func (s *stubAnchorCardPort) SaveProductCard(_ context.Context, req agentdto.SaveAnchorProductCardRequest) (agentdto.AnchorCardRecord, error) {
	s.saveProdHits++
	s.lastProdReq = req
	rev := 1
	if !req.Create {
		rev = req.ExpectedRevision + 1
	}
	rec := agentdto.AnchorCardRecord{
		ID: req.CardID, Kind: "product", Name: req.Name,
		CoverStorageKey: req.CoverStorageKey,
		Revision:        rev, Definition: req.Definition,
	}
	s.cards[rec.ID] = rec
	return rec, nil
}

func TestAnchorCardSearchAndPlaceInBatch(t *testing.T) {
	port := newStubAnchorCardPort()
	charDef, _ := json.Marshal(map[string]any{
		"name":             "林晚",
		"role":             "女主角",
		"selectedOutfitId": "outfit-1",
		"outfits": []any{
			map[string]any{"id": "outfit-1", "label": "风衣", "storageKey": "resource:img-char-1"},
		},
	})
	port.cards["ccard_abc123"] = agentdto.AnchorCardRecord{
		ID: "ccard_abc123", Kind: "character", Name: "林晚", Role: "女主角",
		SelectedOutfit: "outfit-1", Revision: 2, Definition: charDef,
	}

	canvas := &stubToolsCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-1", Revision: 1,
			Nodes: []map[string]any{
				{"id": "script-1", "type": "text", "title": "主剧本", "position": map[string]any{"x": 0.0, "y": 0.0}},
			},
		},
	}
	reg := NewRegistry(canvas, nil, nil, nil, nil, nil, nil).WithAnchorCards(port)
	execCtx := &ExecContext{Ctx: context.Background(), UserID: "u1", ProjectID: "proj-1", RunID: "run-1", CallID: "call-1"}

	// 1) 检索
	searchRes, _, err := reg.Execute(execCtx, "anchor_card_search", map[string]any{"kind": "character", "query": "林晚"})
	if err != nil || searchRes["ok"] != true {
		t.Fatalf("search failed: err=%v res=%+v", err, searchRes)
	}
	items, _ := searchRes["items"].([]map[string]any)
	if len(items) != 1 || items[0]["cardId"] != "ccard_abc123" {
		t.Fatalf("unexpected search items: %+v", items)
	}

	// 2) 通过 apply_canvas_batch 放置角色卡，校验不会创建连入卡片的入边
	batchRes, _, err := reg.Execute(execCtx, "apply_canvas_batch", map[string]any{
		"actions": []any{
			map[string]any{
				"tool": "place_anchor_card",
				"ref":  "hero",
				"arguments": map[string]any{
					"kind":          "character",
					"cardId":        "ccard_abc123",
					"sourceNodeIds": []any{"script-1"},
				},
			},
		},
	})
	if err != nil || batchRes["ok"] != true {
		t.Fatalf("batch place_anchor_card failed: err=%v res=%+v", err, batchRes)
	}
	if len(canvas.applies) != 1 || len(canvas.applies[0]) != 1 {
		t.Fatalf("expected exactly 1 create_node op (no incoming connection), got %+v", canvas.applies)
	}
	if canvas.applies[0][0]["type"] != "create_node" {
		t.Fatalf("unexpected op type: %+v", canvas.applies[0][0])
	}
}

func TestUpsertCharacterCardGuardsAndPreviewIsolation(t *testing.T) {
	port := newStubAnchorCardPort()
	canvas := &stubToolsCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-1", Revision: 3,
			Nodes: []map[string]any{
				{
					"id": "img-ready", "type": "image", "title": "林晚定妆照",
					"position": map[string]any{"x": 100.0, "y": 100.0},
					"metadata": map[string]any{
						"status":     "success",
						"storageKey": "resource:res-char-1",
						"content":    "/api/resources/res-char-1/file",
					},
				},
			},
		},
	}
	reg := NewRegistry(canvas, nil, nil, nil, nil, nil, nil).WithAnchorCards(port)
	execCtx := &ExecContext{Ctx: context.Background(), UserID: "u1", ProjectID: "proj-1", RunID: "run-1", CallID: "call-char"}

	// 1) 拒绝无图空壳卡
	noImgRes, _, err := reg.Execute(execCtx, "upsert_character_card_node", map[string]any{"name": "空壳角色"})
	if err != nil || noImgRes["ok"] != false || noImgRes["code"] != "image_reference_required" {
		t.Fatalf("expected image_reference_required, got err=%v res=%+v", err, noImgRes)
	}
	if port.saveCharHits != 0 {
		t.Fatalf("empty card must not touch library, hits=%d", port.saveCharHits)
	}

	// 2) 资源越权/未就绪拦截
	port.verifyErr = errors.New("资源不属于当前账号")
	forbidRes, _, err := reg.Execute(execCtx, "upsert_character_card_node", map[string]any{"name": "林晚", "imageNodeId": "img-ready"})
	if err != nil || forbidRes["ok"] != false || forbidRes["code"] != "resource_unavailable" {
		t.Fatalf("expected resource_unavailable, got err=%v res=%+v", err, forbidRes)
	}
	port.verifyErr = nil

	// 3) 审批 Preview 冻结阶段零写卡库表，冻结载荷携带确定性 ccard_* ID
	var capturedSync *agentdto.FrozenAnchorCardSync
	execCtx.Preview = func(_ int64, _ []map[string]any, _ map[string]any, effects ToolSideEffects) error {
		capturedSync = effects.AnchorCardSync
		return nil
	}
	previewRes, _, err := reg.Execute(execCtx, "upsert_character_card_node", map[string]any{
		"name": "林晚", "role": "女主角", "imageNodeId": "img-ready",
	})
	if err != nil || previewRes["code"] != "waiting_approval" {
		t.Fatalf("expected waiting_approval in preview, got err=%v res=%+v", err, previewRes)
	}
	if port.saveCharHits != 0 {
		t.Fatalf("preview stage must NOT write library, hits=%d", port.saveCharHits)
	}
	if capturedSync == nil || capturedSync.Kind != "character" || capturedSync.Character == nil || !strings.HasPrefix(capturedSync.Character.CardID, "ccard_") || !capturedSync.Character.Create {
		t.Fatalf("unexpected frozen sync payload: %+v", capturedSync)
	}

	// 4) 无 Preview 直写路径正常落库并回绑
	execCtx.Preview = nil
	okRes, _, err := reg.Execute(execCtx, "upsert_character_card_node", map[string]any{
		"name": "林晚", "role": "女主角", "imageNodeId": "img-ready",
	})
	if err != nil || okRes["ok"] != true {
		t.Fatalf("direct upsert character failed: err=%v res=%+v", err, okRes)
	}
	if port.saveCharHits != 1 || !strings.HasPrefix(stringValue(okRes["sourceCardId"]), "ccard_") {
		t.Fatalf("expected 1 library save with ccard_* id, hits=%d res=%+v", port.saveCharHits, okRes)
	}
}

func TestUpsertProductCardFactsGuardComplianceAndMediaExpansion(t *testing.T) {
	port := newStubAnchorCardPort()
	canvas := &stubToolsCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-1", Revision: 1,
			Nodes: []map[string]any{
				{
					"id": "img-prod-1", "type": "image", "title": "保温杯正面",
					"metadata": map[string]any{"status": "success", "storageKey": "resource:res-p1"},
				},
				{
					"id": "img-prod-2", "type": "image", "title": "保温杯透明主体",
					"metadata": map[string]any{"status": "success", "storageKey": "resource:res-p2"},
				},
				{
					"id": "char-node-1", "type": "character", "title": "林晚",
					"metadata": map[string]any{
						"sourceCardId": "ccard_1",
						"content":      "林晚 · 女主角",
						"characterCard": map[string]any{
							"name":                   "林晚",
							"voiceLanguage":          "普通话",
							"voiceTimbre":            "清冷克制",
							"voiceName":              "林晚音色",
							"voiceSampleResourceKey": "resource:res-voice-1",
							"selectedOutfitId":       "outfit-1",
							"outfits": []any{
								map[string]any{"id": "outfit-1", "label": "日常", "storageKey": "resource:res-char-img"},
							},
						},
					},
				},
			},
		},
	}
	catalog := &stubToolsCatalog{}
	reg := NewRegistry(canvas, catalog, nil, nil, nil, nil, nil).WithAnchorCards(port)
	execCtx := &ExecContext{Ctx: context.Background(), UserID: "u1", ProjectID: "proj-1", RunID: "run-2", CallID: "call-prod"}

	// 1) 创建商品卡并回传广告法 complianceWarnings
	prodRes, _, err := reg.Execute(execCtx, "upsert_product_card_node", map[string]any{
		"name":          "极光保温杯",
		"visualAnchor":  "冰川蓝磨砂杯身",
		"sellingPoints": []any{"全网第一保温效果", "国家级品质认证"},
		"images": []any{
			map[string]any{"imageNodeId": "img-prod-2", "angle": "cutout"},
			map[string]any{"imageNodeId": "img-prod-1", "angle": "front"},
		},
	})
	if err != nil || prodRes["ok"] != true {
		t.Fatalf("upsert product failed: err=%v res=%+v", err, prodRes)
	}
	warnings, _ := prodRes["complianceWarnings"].([]adcompliance.FieldViolation)
	if len(warnings) < 2 {
		t.Fatalf("expected >=2 complianceWarnings, got %+v", prodRes["complianceWarnings"])
	}

	// 将新建的商品卡节点回灌快照，测试 get_canvas_summary、preflight_media 与媒体展开
	createdOp := canvas.applies[0][0]
	createdProdNode := createdOp["node"].(map[string]any)
	prodNodeID := nodeIDOf(createdProdNode)
	canvas.project.Nodes = append(canvas.project.Nodes, createdProdNode)

	// 2) get_canvas_summary 输出紧凑 anchorCardIndex 且不把卡片文本误标为 mediaUrl
	sumRes, _, err := reg.Execute(execCtx, "get_canvas_summary", map[string]any{})
	if err != nil || sumRes["ok"] != true {
		t.Fatalf("get_canvas_summary failed: err=%v res=%+v", err, sumRes)
	}
	if sumRes["anchorCardIndex"] == nil {
		t.Fatalf("expected anchorCardIndex in summary: %+v", sumRes)
	}
	for _, rawNode := range sumRes["nodes"].([]map[string]any) {
		if rawNode["type"] == "character" || rawNode["type"] == "product" {
			if _, hasURL := rawNode["mediaUrl"]; hasURL {
				t.Fatalf("anchor card node must not expose fake mediaUrl: %+v", rawNode)
			}
		}
	}

	// 3) preflight_media 展开角色卡（图+声）与商品卡（2张图）
	pfRes, _, err := reg.Execute(execCtx, "preflight_media", map[string]any{
		"mode":          "video",
		"prompt":        "林晚手持极光保温杯说话",
		"sourceNodeIds": []any{"char-node-1", prodNodeID},
	})
	if err != nil || pfRes["ok"] != true {
		t.Fatalf("preflight_media failed: err=%v res=%+v", err, pfRes)
	}
	gotTypes, _ := catalog.lastPreflightInput["sourceTypes"].([]any)
	// char-node-1 -> image + audio; prodNode -> image + image => 共 4 个有效媒体类型
	if len(gotTypes) != 4 {
		t.Fatalf("expected 4 expanded sourceTypes [image, audio, image, image], got %+v", gotTypes)
	}

	// 4) expandMediaSourcesWithAnchorCards 校验图/声展开及视觉模式价格物理隔离
	expanded, missing := expandMediaSourcesWithAnchorCards(canvas.project.Nodes, []string{"char-node-1", prodNodeID}, "video")
	if missing != "" {
		t.Fatalf("unexpected missing node: %s", missing)
	}
	if len(expanded.ImageRefs) != 3 {
		t.Fatalf("expected 3 image refs (1 char + 2 prod), got %+v", expanded.ImageRefs)
	}
	if len(expanded.AudioRefs) != 1 || expanded.AudioRefs[0].StorageKey != "resource:res-voice-1" {
		t.Fatalf("expected 1 character voice audio ref, got %+v", expanded.AudioRefs)
	}
	if !strings.Contains(expanded.AnchorPromptBlock, "【角色声音：林晚】") || !strings.Contains(expanded.AnchorPromptBlock, "冰川蓝磨砂杯身") {
		t.Fatalf("missing expected anchor prompt content: %s", expanded.AnchorPromptBlock)
	}
}
