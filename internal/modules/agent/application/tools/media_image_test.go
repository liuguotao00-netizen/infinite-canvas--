package tools

import (
	"context"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

type stubToolsCanvas struct {
	project agentdto.CanvasProjectSnapshot
	applies [][]map[string]any
}

func (s *stubToolsCanvas) GetProject(context.Context, string, string) (agentdto.CanvasProjectSnapshot, error) {
	return s.project, nil
}

func (s *stubToolsCanvas) ApplyOperations(_ context.Context, _, _, mutationID string, _ int64, operations []map[string]any) (agentdto.CanvasApplyResult, error) {
	s.applies = append(s.applies, operations)
	s.project.Revision++
	return agentdto.CanvasApplyResult{Revision: s.project.Revision, MutationID: mutationID}, nil
}

func (s *stubToolsCanvas) ApplyOperationsWithSnapshot(_ context.Context, _, _, mutationID string, _ int64, operations []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	s.applies = append(s.applies, operations)
	s.project.Revision++
	return agentdto.CanvasSemanticSnapshotResult{Revision: s.project.Revision, MutationID: mutationID}, nil
}

func (s *stubToolsCanvas) UndoSemanticSnapshot(context.Context, string, string, string, string, string, func(unit any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, nil
}

func (s *stubToolsCanvas) RenameProject(context.Context, string, string, string) error { return nil }

type stubToolsCatalog struct {
	lastPreflightInput map[string]any
	preflightResp      map[string]any
}

func (s *stubToolsCatalog) ResolveTextModel(context.Context, string, agentdto.ModelSelection, []string) (agentdto.ResolvedModelInfo, error) {
	return agentdto.ResolvedModelInfo{}, nil
}
func (s *stubToolsCatalog) ListTextModels(context.Context, string) ([]agentdto.ResolvedModelInfo, error) {
	return nil, nil
}
func (s *stubToolsCatalog) ListMediaModels(context.Context, string, string, string, string, []string) ([]map[string]any, error) {
	return nil, nil
}
func (s *stubToolsCatalog) PreflightMedia(_ context.Context, _ string, input map[string]any) (map[string]any, error) {
	s.lastPreflightInput = jsonCloneMap(input)
	if s.preflightResp != nil {
		return s.preflightResp, nil
	}
	return map[string]any{
		"ok": true, "mode": input["mode"], "model": "video-model", "channelId": "ch-1",
		"selection": map[string]any{"kind": "channel", "channelId": "ch-1", "modelKey": "video-model"},
		"normalized": map[string]any{
			"model": "video-model", "channelId": "ch-1",
			"size": "", "quality": "", "vquality": stringValue(input["vquality"]), "count": 1,
		},
	}, nil
}
func (s *stubToolsCatalog) GenerationConfig(context.Context, string, agentdto.ModelSelection) (map[string]any, error) {
	return nil, nil
}

type stubToolsMedia struct{}

func (stubToolsMedia) QuoteMedia(context.Context, agentdto.MediaTaskRequest) (agentdto.MediaPrice, error) {
	return agentdto.MediaPrice{}, nil
}
func (stubToolsMedia) CreateAndWaitTask(context.Context, agentdto.MediaTaskRequest, func(string)) (agentdto.MediaTaskResult, error) {
	return agentdto.MediaTaskResult{}, nil
}
func (stubToolsMedia) AgentMediaTaskID(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (stubToolsMedia) GetTask(context.Context, string, string) (agentdto.MediaTaskResult, error) {
	return agentdto.MediaTaskResult{}, nil
}

func TestExecuteMediaReuseNodeClearsVideoDraftAndTransientMetadata(t *testing.T) {
	canvas := &stubToolsCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-1", Revision: 3,
			Nodes: []map[string]any{
				{
					"id": "vid-1", "type": "video", "title": "旧视频样片节点",
					"position": map[string]any{"x": 0, "y": 0}, "width": 420.0, "height": 236.0,
					"metadata": map[string]any{
						"status":                  "error",
						"content":                 "",
						"taskId":                  "task-old",
						"videoDraft":              true,
						"videoDraftStage":         "draft_ready",
						"videoDraftSourceTaskId":  "task-draft-src",
						"videoDraftResolution":    "360p",
						"videoDraftError":         "升级失败",
						"videoDraftReferenceOnly": true,
						"generationFailure":       map[string]any{"code": "failed"},
						"deliveryReceipt":         map[string]any{"receiptKey": "rk-1"},
						"inputSnapshot":           map[string]any{"fingerprint": "old-fp", "entries": []any{}, "prompt": "旧提示词"},
						"taskBackend":             "workflow",
						"taskStatus":              "failed",
						"failedPromptFingerprint": "fp-old",
					},
				},
			},
			Connections: []map[string]any{},
		},
	}
	catalog := &stubToolsCatalog{}
	reg := NewRegistry(canvas, catalog, nil, stubToolsMedia{}, nil, nil, nil)

	var previewOps []map[string]any
	var preparedReq agentdto.MediaTaskRequest
	ec := &ExecContext{
		Ctx: context.Background(), RunID: "run-1", CallID: "call-1",
		UserID: "u1", ProjectID: "proj-1", ConversationID: "c1",
		Preview: func(_ int64, ops []map[string]any, _ map[string]any, _ ToolSideEffects) error {
			previewOps = ops
			return nil
		},
		PreparePayment: func(req agentdto.MediaTaskRequest) error {
			preparedReq = req
			return nil
		},
	}
	res, _, err := reg.executeMedia(ec, "generate_video", map[string]any{
		"nodeId": "vid-1", "prompt": "重新生成正式视频", "sourceNodeIds": []any{}, "seconds": 5,
	})
	if err != nil || res["code"] != "waiting_approval" {
		t.Fatalf("executeMedia reuse failed: res=%+v err=%v", res, err)
	}
	if preparedReq.NodeID != "vid-1" || len(previewOps) == 0 {
		t.Fatalf("expected preview patch op for reused node, ops=%+v req=%+v", previewOps, preparedReq)
	}
	patchOp := previewOps[0]
	if patchOp["type"] != "patch_node" {
		t.Fatalf("expected patch_node, got %+v", patchOp)
	}
	patch, _ := patchOp["patch"].(map[string]any)
	before, _ := patchOp["before"].(map[string]any)
	expectedCleared := []string{
		"videoDraft", "videoDraftStage", "videoDraftSourceTaskId",
		"videoDraftResolution", "videoDraftError", "videoDraftReferenceOnly",
		"generationFailure", "deliveryReceipt", "inputSnapshot", "taskBackend",
		"taskStatus", "failedPromptFingerprint",
	}
	for _, key := range expectedCleared {
		path := "metadata." + key
		val, exists := patch[path]
		if !exists || val != nil {
			t.Fatalf("reuseNodeID patch 未将 %s 清为 nil: exists=%v val=%#v", path, exists, val)
		}
		if _, hasBefore := before[path]; !hasBefore || before[path] == nil {
			t.Fatalf("reuseNodeID before 缺少 %s 原值: before=%#v", path, before[path])
		}
	}
}

func TestExecuteMediaForwardsPreflightOptionsVQualityAndVideoOperation(t *testing.T) {
	t.Run("video forwards vquality and explicit videoOperation without hardcoding mode", func(t *testing.T) {
		canvas := &stubToolsCanvas{
			project: agentdto.CanvasProjectSnapshot{
				ID: "proj-1", Revision: 1,
				Nodes: []map[string]any{
					{
						"id": "img-1", "type": "image", "title": "参考图",
						"position": map[string]any{"x": 0, "y": 0}, "width": 320.0, "height": 240.0,
						"metadata": map[string]any{"content": "/api/resources/r1/file", "storageKey": "sk-1", "status": "success"},
					},
				},
				Connections: []map[string]any{},
			},
		}
		catalog := &stubToolsCatalog{}
		reg := NewRegistry(canvas, catalog, nil, stubToolsMedia{}, nil, nil, nil)

		var preparedReq agentdto.MediaTaskRequest
		ec := &ExecContext{
			Ctx: context.Background(), RunID: "run-2", CallID: "call-2",
			UserID: "u1", ProjectID: "proj-1", ConversationID: "c1",
			Preview:        func(int64, []map[string]any, map[string]any, ToolSideEffects) error { return nil },
			PreparePayment: func(req agentdto.MediaTaskRequest) error { preparedReq = req; return nil },
		}
		res, _, err := reg.executeMedia(ec, "generate_video", map[string]any{
			"prompt": "参考图延展镜头", "sourceNodeIds": []any{"img-1"}, "seconds": 6,
			"vquality": "1080p", "videoOperation": "reference_to_video",
			"quality": "", "imageResolution": "   ",
		})
		if err != nil || res["code"] != "waiting_approval" {
			t.Fatalf("executeMedia video failed: res=%+v err=%v", res, err)
		}
		if catalog.lastPreflightInput["vquality"] != "1080p" {
			t.Fatalf("preflightInput 缺少 vquality: %+v", catalog.lastPreflightInput)
		}
		if catalog.lastPreflightInput["videoOperation"] != "reference_to_video" || catalog.lastPreflightInput["operation"] != "reference_to_video" {
			t.Fatalf("preflightInput 缺少 videoOperation/operation: %+v", catalog.lastPreflightInput)
		}
		if _, exists := catalog.lastPreflightInput["quality"]; exists {
			t.Fatalf("空串 quality 不应写入 preflightInput: %+v", catalog.lastPreflightInput)
		}
		if _, exists := catalog.lastPreflightInput["imageResolution"]; exists {
			t.Fatalf("空白 imageResolution 不应写入 preflightInput: %+v", catalog.lastPreflightInput)
		}
		if preparedReq.Options["vquality"] != "1080p" {
			t.Fatalf("taskReq.Options 缺少 vquality 透传: %+v", preparedReq.Options)
		}
		if preparedReq.Operation != "reference_to_video" {
			t.Fatalf("taskReq.Operation 被错误硬编码，期望 reference_to_video，实际 %q", preparedReq.Operation)
		}
	})

	t.Run("image forwards non-empty quality and imageResolution to preflight", func(t *testing.T) {
		canvas := &stubToolsCanvas{
			project: agentdto.CanvasProjectSnapshot{ID: "proj-1", Revision: 1, Nodes: []map[string]any{}, Connections: []map[string]any{}},
		}
		catalog := &stubToolsCatalog{}
		reg := NewRegistry(canvas, catalog, nil, stubToolsMedia{}, nil, nil, nil)

		var preparedReq agentdto.MediaTaskRequest
		ec := &ExecContext{
			Ctx: context.Background(), RunID: "run-3", CallID: "call-3",
			UserID: "u1", ProjectID: "proj-1", ConversationID: "c1",
			Preview:        func(int64, []map[string]any, map[string]any, ToolSideEffects) error { return nil },
			PreparePayment: func(req agentdto.MediaTaskRequest) error { preparedReq = req; return nil },
		}
		res, _, err := reg.executeMedia(ec, "generate_image", map[string]any{
			"prompt": "高清建筑海报", "sourceNodeIds": []any{},
			"quality": "high", "imageResolution": "2K", "vquality": "",
		})
		if err != nil || res["code"] != "waiting_approval" {
			t.Fatalf("executeMedia image failed: res=%+v err=%v", res, err)
		}
		if catalog.lastPreflightInput["quality"] != "high" || catalog.lastPreflightInput["imageResolution"] != "2K" {
			t.Fatalf("image preflightInput 缺少 quality/imageResolution: %+v", catalog.lastPreflightInput)
		}
		if _, exists := catalog.lastPreflightInput["vquality"]; exists {
			t.Fatalf("空串 vquality 不应写入 preflightInput: %+v", catalog.lastPreflightInput)
		}
		if preparedReq.Operation != "image" || preparedReq.Options["quality"] != "high" || preparedReq.Options["imageResolution"] != "2K" {
			t.Fatalf("image taskReq 字段错误: %+v", preparedReq)
		}
	})
}

func TestWriteMediaNodeStateStampsInputSnapshotOnSuccess(t *testing.T) {
	canvas := &stubToolsCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-1", Revision: 5,
			Nodes: []map[string]any{
				{
					"id": "src-img-1", "type": "image", "title": "原图",
					"metadata": map[string]any{
						"status":     "success",
						"storageKey": "resource:src-res-1",
						"content":    "/api/resources/src-res-1/file",
					},
				},
				{
					"id": "out-img-1", "type": "image", "title": "主图03",
					"metadata": map[string]any{
						"status":          "loading",
						"clientTaskId":    "attempt-1",
						"taskId":          "task-1",
						"model":           "GPT-Image-2",
						"channelId":       "ch-1",
						"size":            "1024x1024",
						"quality":         "auto",
						"count":           float64(1),
						"prompt":          "去顽渍不伤衣卖点主图",
						"composerContent": "去顽渍不伤衣卖点主图",
						"generationSpec": map[string]any{
							"version":       float64(1),
							"mode":          "image",
							"prompt":        "去顽渍不伤衣卖点主图",
							"textInputMode": "append-sources",
							"options":       map[string]any{"size": "1024x1024", "quality": "auto", "count": float64(1)},
							"referenceBindings": []any{
								map[string]any{
									"id": "src-img-1", "nodeId": "src-img-1", "mediaType": "image",
									"role": "reference", "order": float64(0), "resolution": "latest",
								},
							},
						},
					},
				},
			},
			Connections: []map[string]any{
				{"id": "conn-1", "fromNodeId": "src-img-1", "toNodeId": "out-img-1"},
			},
		},
	}
	reg := NewRegistry(canvas, &stubToolsCatalog{}, nil, stubToolsMedia{}, nil, nil, nil)
	ec := &ExecContext{Ctx: context.Background(), UserID: "u1", ProjectID: "proj-1", RunID: "run-1", CallID: "call-1"}
	err := reg.writeMediaNodeState(ec, "out-img-1", "attempt-1", "task-1", map[string]any{
		"status":     "success",
		"storageKey": "resource:out-res-1",
		"content":    "/api/resources/out-res-1/file",
		"assetId":    "ua-1",
	})
	if err != nil {
		t.Fatalf("writeMediaNodeState failed: %v", err)
	}
	if len(canvas.applies) != 1 || len(canvas.applies[0]) != 1 || canvas.applies[0][0]["type"] != "patch_node" {
		t.Fatalf("expected 1 patch_node op, got %+v", canvas.applies)
	}
	patch, _ := canvas.applies[0][0]["patch"].(map[string]any)
	snap, ok := patch["metadata.inputSnapshot"].(map[string]any)
	if !ok {
		t.Fatalf("expected metadata.inputSnapshot in patch, got %+v", patch)
	}
	if snap["model"] != "GPT-Image-2@ch-1" || snap["prompt"] != "去顽渍不伤衣卖点主图" {
		t.Fatalf("unexpected inputSnapshot model/prompt: %+v", snap)
	}
	if snap["fingerprint"] == "" || snap["parameters"] == "" {
		t.Fatalf("expected non-empty fingerprint and parameters: %+v", snap)
	}
	entries, _ := snap["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %+v", snap["entries"])
	}
	firstEntry, _ := entries[0].(map[string]any)
	if firstEntry["resourceId"] != "resource:src-res-1" || firstEntry["nodeId"] != "src-img-1" {
		t.Fatalf("unexpected entry: %+v", firstEntry)
	}
}

func TestMediaGenerationSpecMultiImageProductCardBindingsAndNormalizedSize(t *testing.T) {
	canvas := &stubToolsCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-ecom", Revision: 1,
			Nodes: []map[string]any{
				{
					"id": "prod-multi", "type": "product", "title": "洗衣液商品卡",
					"position": map[string]any{"x": 100.0, "y": 100.0}, "width": 280.0, "height": 360.0,
					"metadata": map[string]any{
						"status":  "success",
						"content": "洗衣液摘要",
						"productCard": map[string]any{
							"name":           "洗衣液",
							"verifiedSpecs":  "5kg/桶",
							"sellingPoints":  []any{"72小时留香"},
							"activeImageIds": []any{"img-1", "img-2", "img-3"},
							"images": []any{
								map[string]any{"id": "img-1", "angle": "front", "storageKey": "resource:p1"},
								map[string]any{"id": "img-2", "angle": "side", "storageKey": "resource:p2"},
								map[string]any{"id": "img-3", "angle": "back", "storageKey": "resource:p3"},
							},
						},
					},
				},
				{
					"id": "txt-plan-1", "type": "text", "title": "分镜01规划",
					"position": map[string]any{"x": 500.0, "y": 100.0}, "width": 340.0, "height": 240.0,
					"metadata": map[string]any{
						"status":  "success",
						"content": "内部备注：第一张主图白底构图",
					},
				},
			},
			Connections: []map[string]any{},
		},
	}
	catalog := &stubToolsCatalog{
		preflightResp: map[string]any{
			"ok": true, "mode": "image", "model": "gpt-image-2", "channelId": "ch-1",
			"selection": map[string]any{"kind": "channel", "channelId": "ch-1", "modelKey": "gpt-image-2"},
			"normalized": map[string]any{
				"model": "gpt-image-2", "channelId": "ch-1",
				"size": "1024x1536", "quality": "high", "count": 1,
			},
		},
	}
	reg := NewRegistry(canvas, catalog, nil, stubToolsMedia{}, nil, nil, nil)

	var previewOps []map[string]any
	var preparedReq agentdto.MediaTaskRequest
	ec := &ExecContext{
		Ctx: context.Background(), RunID: "run-ecom", CallID: "call-ecom",
		UserID: "u1", ProjectID: "proj-ecom", ConversationID: "c1",
		Preview: func(_ int64, ops []map[string]any, _ map[string]any, _ ToolSideEffects) error {
			previewOps = ops
			return nil
		},
		PreparePayment: func(req agentdto.MediaTaskRequest) error {
			preparedReq = req
			return nil
		},
	}

	res, _, err := reg.executeMedia(ec, "generate_image", map[string]any{
		"prompt":        "植萃洗衣液白底电商主图，5kg/桶",
		"sourceNodeIds": []any{"prod-multi", "txt-plan-1"},
		"size":          "3:4",
	})
	if err != nil || res["code"] != "waiting_approval" {
		t.Fatalf("executeMedia failed: res=%+v err=%v", res, err)
	}
	if preparedReq.Options["size"] != "1024x1536" {
		t.Fatalf("expected taskReq.Options[size] normalized to 1024x1536, got %+v", preparedReq.Options)
	}
	if len(preparedReq.ReferenceImages) != 3 {
		t.Fatalf("expected 3 expanded reference images from product card, got %d", len(preparedReq.ReferenceImages))
	}

	createOp := previewOps[0]
	createdNode, _ := createOp["node"].(map[string]any)
	meta := metadataOf(createdNode)
	if meta["generationType"] != "edit" {
		t.Fatalf("expected generationType=edit when reference images exist, got %v", meta["generationType"])
	}
	if meta["size"] != "1024x1536" {
		t.Fatalf("expected node metadata.size normalized to 1024x1536, got %v", meta["size"])
	}
	spec, _ := meta["generationSpec"].(map[string]any)
	if spec["textInputMode"] != "prompt-only" {
		t.Fatalf("expected textInputMode=prompt-only, got %v", spec["textInputMode"])
	}
	specOpts, _ := spec["options"].(map[string]any)
	if specOpts["size"] != "1024x1536" {
		t.Fatalf("expected generationSpec.options.size=1024x1536, got %+v", specOpts)
	}
	bindings, _ := spec["referenceBindings"].([]any)
	if len(bindings) != 2 {
		t.Fatalf("expected 2 node-level referenceBindings, got %+v", bindings)
	}
	b0, _ := bindings[0].(map[string]any)
	b1, _ := bindings[1].(map[string]any)
	if b0["nodeId"] != "prod-multi" || b0["mediaType"] != "image" || b0["role"] != "reference" {
		t.Fatalf("unexpected binding[0] for multi-image product card: %+v", b0)
	}
	if b1["nodeId"] != "txt-plan-1" || b1["mediaType"] != "text" || b1["role"] != "source-text" {
		t.Fatalf("binding[1] for text node was corrupted by multi-image expansion offset: %+v", b1)
	}
}

func TestCanvasCenterFromProjectRawSupportsViewportKAndSkipsEmptyGroup(t *testing.T) {
	// 1. 画布含巨型空 group 与真实内容节点、且 viewport 仅含平移偏移 {x, y, k} 时，优先以内容节点中心为准，不被空 group 扭曲。
	withContent := projectSnapshot{
		Nodes: []map[string]any{
			{"id": "huge-grp", "type": "group", "position": map[string]any{"x": -5000.0, "y": -5000.0}, "width": 20000.0, "height": 20000.0},
			{"id": "real-1", "type": "product", "position": map[string]any{"x": 100.0, "y": 200.0}, "width": 300.0, "height": 400.0},
		},
		Raw: map[string]any{"viewport": map[string]any{"x": -1800.0, "y": -900.0, "k": 1.5}},
	}
	gotContentCenter := canvasCenterFromProjectRaw(withContent)
	if gotContentCenter.X != 250 || gotContentCenter.Y != 400 {
		t.Fatalf("expected content center (250, 400) ignoring huge group, got %+v", gotContentCenter)
	}

	// 2. 空画布（或仅含空 group）且带 viewport {x, y, k} 时，按 (-x/k, -y/k) 反算世界坐标。
	emptyWithViewportK := projectSnapshot{
		Nodes: []map[string]any{
			{"id": "empty-grp", "type": "group", "position": map[string]any{"x": 0.0, "y": 0.0}, "width": 5000.0, "height": 5000.0},
		},
		Raw: map[string]any{"viewport": map[string]any{"x": -1800.0, "y": -900.0, "k": 1.5}},
	}
	gotViewportCenter := canvasCenterFromProjectRaw(emptyWithViewportK)
	if gotViewportCenter.X != 1200 || gotViewportCenter.Y != 600 {
		t.Fatalf("expected viewport k world fallback (1200, 600), got %+v", gotViewportCenter)
	}
}
