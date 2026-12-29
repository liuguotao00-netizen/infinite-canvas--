package application

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"strings"
	"testing"

	"mfncanvas/internal/modules/agent/application/mediainspect"
	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

type stubImagePreparePort struct {
	resources map[string]agentdto.ResourceMeta
	uploads   []struct {
		fileName       string
		data           []byte
		width          int
		height         int
		idempotencyKey string
	}
}

func (p *stubImagePreparePort) InspectResource(_ context.Context, _ string, resourceID string) (agentdto.ResourceMeta, error) {
	if meta, ok := p.resources[resourceID]; ok {
		return meta, nil
	}
	return agentdto.ResourceMeta{}, errors.New("resource not found")
}

func (p *stubImagePreparePort) UploadAnnotationPNG(_ context.Context, _ string, fileName string, data []byte, width, height int, idempotencyKey string) (agentdto.ResourceMeta, error) {
	p.uploads = append(p.uploads, struct {
		fileName       string
		data           []byte
		width          int
		height         int
		idempotencyKey string
	}{fileName: fileName, data: append([]byte(nil), data...), width: width, height: height, idempotencyKey: idempotencyKey})
	return agentdto.ResourceMeta{
		ID:         "res-ann-1",
		StorageKey: "resource:res-ann-1",
		MimeType:   "image/png",
		Bytes:      int64(len(data)),
		Width:      width,
		Height:     height,
		Status:     "ready",
	}, nil
}

func newImagePrepareTestSnapshot() *agentdto.CanvasProjectSnapshot {
	return &agentdto.CanvasProjectSnapshot{
		ID:       "proj-1",
		Title:    "视觉测试画布",
		Revision: 3,
		Nodes: []map[string]any{
			{
				"id": "img-a", "type": "image", "title": "主角设定图", "width": 512.0, "height": 512.0,
				"metadata": map[string]any{"status": "success", "storageKey": "resource:res-a", "content": "/api/resources/res-a/file", "naturalWidth": 1024, "naturalHeight": 768},
			},
			{
				"id": "img-b", "type": "panorama", "title": "全景背景", "width": 680.0, "height": 340.0,
				"metadata": map[string]any{"status": "success", "storageKey": "resource:res-b", "content": "/api/resources/res-b/file", "naturalWidth": 2048, "naturalHeight": 1024},
			},
			{
				"id": "img-loading", "type": "image", "title": "生成中图片",
				"metadata": map[string]any{"status": "loading", "storageKey": "resource:res-a"},
			},
			{
				"id": "img-dataurl", "type": "image", "title": "临时预览图",
				"metadata": map[string]any{"status": "success", "content": "data:image/png;base64,AAAA"},
			},
			{
				"id": "txt-1", "type": "text", "title": "剧本",
				"metadata": map[string]any{"status": "idle", "content": "你好"},
			},
		},
	}
}

func TestInspectCanvasImagesValidationAndBudget(t *testing.T) {
	port := &stubImagePreparePort{
		resources: map[string]agentdto.ResourceMeta{
			"res-a": {ID: "res-a", StorageKey: "resource:res-a", MimeType: "image/png", Bytes: 4096, Width: 1024, Height: 768, Status: "ready"},
			"res-b": {ID: "res-b", StorageKey: "resource:res-b", MimeType: "image/jpeg", Bytes: 8192, Width: 2048, Height: 1024, Status: "ready"},
		},
	}
	svc := &Service{imagePreparer: &mediainspect.ImagePreparer{Prepare: port}}
	snap := newImagePrepareTestSnapshot()
	visionModel := agentdto.ResolvedModelInfo{SupportsImages: true, MaxImages: 4}

	// 1. 纯文本模型必须拒绝看图
	res, staged, err := svc.imagePreparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
		UserID: "u1", ProjectID: "proj-1", CallID: "c0", NodeIDs: []string{"img-a"}, Purpose: "看构图",
		Model: agentdto.ResolvedModelInfo{SupportsImages: false, MaxImages: 0}, Snapshot: snap,
	})
	if err != nil || len(staged) != 0 || res["code"] != "vision_not_supported" {
		t.Fatalf("非视觉模型应拒绝看图，实际 res=%+v staged=%d err=%v", res, len(staged), err)
	}

	// 2. 合法批量查看（image + panorama），回执不含 base64，待附图仅存 resource:
	res, staged, err = svc.imagePreparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
		UserID: "u1", ProjectID: "proj-1", CallID: "c1", NodeIDs: []string{"img-a", "img-b"}, Purpose: "对比主角与背景色调",
		Model: visionModel, Snapshot: snap, AlreadyNodeCounts: map[string]int{"img-a": 1},
	})
	if err != nil || res["ok"] != true || len(staged) != 2 {
		t.Fatalf("批量看图应成功，实际 res=%+v staged=%d err=%v", res, len(staged), err)
	}
	if staged[0].StorageKey != "resource:res-a" || staged[0].ImageURL != "resource:res-a" || staged[1].StorageKey != "resource:res-b" {
		t.Fatalf("应保存账号 resource: 引用，实际 %+v", staged)
	}
	if staged[0].Receipt["repeat"] != true {
		t.Fatalf("重复查看同一节点应标记 repeat=true: %+v", staged[0].Receipt)
	}

	// 3. 拒绝 loading、临时 data: URL、文本节点与重复 ID
	for _, tc := range []struct {
		name    string
		nodeIDs []string
		want    string
	}{
		{name: "loading", nodeIDs: []string{"img-loading"}, want: "image_not_ready"},
		{name: "dataurl", nodeIDs: []string{"img-dataurl"}, want: "image_source_missing"},
		{name: "textnode", nodeIDs: []string{"txt-1"}, want: "invalid_node_type"},
		{name: "duplicate", nodeIDs: []string{"img-a", "img-a"}, want: "invalid_arguments"},
	} {
		r, s, e := svc.imagePreparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
			UserID: "u1", ProjectID: "proj-1", CallID: "c-bad", NodeIDs: tc.nodeIDs, Purpose: "核对",
			Model: visionModel, Snapshot: snap,
		})
		if e != nil || len(s) != 0 || r["code"] != tc.want {
			t.Fatalf("%s 期望 code=%s，实际 r=%+v s=%d err=%v", tc.name, tc.want, r, len(s), e)
		}
	}

	// 4. 超过单轮 16 张上限应明确拒绝
	rBudget, _, _ := svc.imagePreparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
		UserID: "u1", ProjectID: "proj-1", CallID: "c-over", NodeIDs: []string{"img-a", "img-b"}, Purpose: "超预算",
		Model: visionModel, Snapshot: snap, AlreadyUsedCalls: 15,
	})
	if rBudget["code"] != "image_inspection_budget_exceeded" {
		t.Fatalf("超过本轮 16 张预算应拒绝，实际 %+v", rBudget)
	}

	// 5. 超过模型单批 MaxImages 上限应明确拒绝
	rBatch, _, _ := svc.imagePreparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
		UserID: "u1", ProjectID: "proj-1", CallID: "c-cap", NodeIDs: []string{"img-a", "img-b"}, Purpose: "超单批",
		Model: visionModel, Snapshot: snap, PendingCount: 3,
	})
	if rBatch["code"] != "image_batch_limit_exceeded" {
		t.Fatalf("超过模型单批上限应拒绝，实际 %+v", rBatch)
	}
}

func TestInjectInspectedImageMessagesPairingAndRetentionWindow(t *testing.T) {
	// 构造 4 个工具轮次：第 1 轮（双看图调用）→ 第 2/3/4 轮（各 1 次看图/读工具）。
	// 验证：
	// 1. 第 1 轮两个并行看图合并为单条 user 多模态消息且紧跟在最后一条 tool 后（绝不拆散 tool×2）；
	// 2. 满 4 个工具轮次时，第 1 轮（早于最近 3 轮）自动降级为逐图文字占位符，第 2、4 轮保持真实 image_url；
	// 3. 若当前模型 MaxImages=1，进一步把第 2 轮图片也降级，只保留最新的第 4 轮图片。
	messages := []map[string]any{
		{"role": "user", "content": "请帮我对比几张图"},
		{"role": "assistant", "toolCalls": []map[string]any{{"id": "c1-a", "name": "canvas_inspect_image"}, {"id": "c1-b", "name": "canvas_inspect_image"}}},
		{"role": "tool", "toolCallId": "c1-a", "name": "canvas_inspect_image", "content": `{"ok":true}`},
		{"role": "tool", "toolCallId": "c1-b", "name": "canvas_inspect_image", "content": `{"ok":true}`},
		{"role": "assistant", "content": "第1轮看完", "toolCalls": []map[string]any{{"id": "c2", "name": "canvas_inspect_image"}}},
		{"role": "tool", "toolCallId": "c2", "name": "canvas_inspect_image", "content": `{"ok":true}`},
		{"role": "assistant", "content": "第2轮看完", "toolCalls": []map[string]any{{"id": "c3", "name": "get_node"}}},
		{"role": "tool", "toolCallId": "c3", "name": "get_node", "content": `{"ok":true}`},
		{"role": "assistant", "content": "第3轮读取", "toolCalls": []map[string]any{{"id": "c4", "name": "canvas_inspect_image"}}},
		{"role": "tool", "toolCallId": "c4", "name": "canvas_inspect_image", "content": `{"ok":true}`},
	}
	sources := make([]messageSource, len(messages))
	for i := range sources {
		sources[i] = prompting.DefaultConversationSource()
	}
	state := &runState{
		DeliveredImageBatches: []deliveredImageBatch{
			{
				Step:    1,
				CallIDs: []string{"c1-a", "c1-b"},
				Inspections: []agentdto.StagedImageInspection{
					{CallID: "c1-a", NodeID: "img-1", Purpose: "看图1", StorageKey: "resource:r1", ImageURL: "resource:r1", Receipt: map[string]any{"nodeId": "img-1"}},
					{CallID: "c1-b", NodeID: "img-2", Purpose: "看图2", StorageKey: "resource:r2", ImageURL: "resource:r2", Receipt: map[string]any{"nodeId": "img-2"}},
				},
			},
			{
				Step:    2,
				CallIDs: []string{"c2"},
				Inspections: []agentdto.StagedImageInspection{
					{CallID: "c2", NodeID: "img-3", Purpose: "看图3", StorageKey: "resource:r3", ImageURL: "resource:r3", Receipt: map[string]any{"nodeId": "img-3"}},
				},
			},
		},
		PendingImageInspections: []agentdto.StagedImageInspection{
			{CallID: "c4", NodeID: "img-4", Purpose: "看图4", StorageKey: "resource:r4", ImageURL: "resource:r4", Receipt: map[string]any{"nodeId": "img-4"}},
		},
	}

	out, outSources := injectInspectedImagesWithSources(messages, sources, state, 4)
	if len(out) != len(outSources) {
		t.Fatalf("消息与来源长度不一致: %d != %d", len(out), len(outSources))
	}
	// 确认第 1 轮两条 tool 之间没有任何 user 消息插入（index 2 和 3 必须是连续的 tool）
	if out[2]["role"] != "tool" || out[3]["role"] != "tool" || out[4]["role"] != "user" {
		t.Fatalf("双看图调用必须连续返回 tool×2 再跟 1 条合并 user 消息，实际 roles=[%v,%v,%v]", out[2]["role"], out[3]["role"], out[4]["role"])
	}
	if outSources[4].Category != agentservice.ContextCategoryCanvasContext {
		t.Fatalf("注入看图消息应归类画布上下文，实际 %q", outSources[4].Category)
	}
	// 第 1 轮已超过 3 轮窗口，应已卸载为纯文字占位符且点名 img-1 / img-2
	evictedParts, _ := out[4]["content"].([]any)
	if len(evictedParts) != 1 || evictedParts[0].(map[string]any)["type"] != "text" {
		t.Fatalf("第 1 轮旧图应降级为单条文字占位，实际 %+v", evictedParts)
	}
	evictedText := stringValue(evictedParts[0].(map[string]any)["text"])
	if !strings.Contains(evictedText, "img-1") || !strings.Contains(evictedText, "img-2") {
		t.Fatalf("卸载占位符应列出本批全部节点 ID，实际 %q", evictedText)
	}

	// 统计真实活跃 image_url 应仅有 img-3 (c2) 与 img-4 (c4) 共 2 张
	countImages := func(msgs []map[string]any) int {
		n := 0
		for _, m := range msgs {
			parts, _ := m["content"].([]any)
			for _, raw := range parts {
				if part, ok := raw.(map[string]any); ok && part["type"] == "image_url" {
					n++
				}
			}
		}
		return n
	}
	if got := countImages(out); got != 2 {
		t.Fatalf("3 轮窗口内应保留 2 张活跃图片，实际 %d", got)
	}

	// 当模型 maxImages=1 时，进一步将较早的 img-3 卸载，只保留最新 img-4
	capped, _ := injectInspectedImagesWithSources(messages, sources, state, 1)
	if got := countImages(capped); got != 1 {
		t.Fatalf("maxImages=1 应只保留 1 张最新图片，实际 %d", got)
	}
	lastParts, _ := capped[len(capped)-1]["content"].([]any)
	foundLatest := false
	for _, raw := range lastParts {
		if part, ok := raw.(map[string]any); ok && part["type"] == "image_url" {
			imgObj, _ := part["image_url"].(map[string]any)
			if imgObj["url"] == "resource:r4" {
				foundLatest = true
			}
		}
	}
	if !foundLatest {
		t.Fatalf("maxImages=1 应保留最新的 resource:r4，实际末条消息 %+v", lastParts)
	}

	// 归档后 Pending 清空且 Delivered 增长
	state.DeliveredImageBatches = mediainspect.ArchivePendingImageInspections(state.DeliveredImageBatches, state.PendingImageInspections, 4)
	state.PendingImageInspections = nil
	if len(state.PendingImageInspections) != 0 || len(state.DeliveredImageBatches) != 3 {
		t.Fatalf("归档状态异常: pending=%d delivered=%d", len(state.PendingImageInspections), len(state.DeliveredImageBatches))
	}
}

func TestPrepareImageTextDetectAndRenderImageAnnotation(t *testing.T) {
	port := &stubImagePreparePort{
		resources: map[string]agentdto.ResourceMeta{
			"res-a": {ID: "res-a", StorageKey: "resource:res-a", MimeType: "image/png", Bytes: 2048, Width: 1024, Height: 768, Status: "ready"},
		},
	}
	svc := &Service{imagePreparer: &mediainspect.ImagePreparer{Prepare: port}}
	snap := newImagePrepareTestSnapshot()

	detectRes, err := svc.imagePreparer.PrepareImageTextDetect(context.Background(), agentdto.ImageTextDetectRequest{
		UserID: "u1", ProjectID: "proj-1", NodeID: "img-a", Snapshot: snap,
	})
	if err != nil || detectRes["ok"] != true || detectRes["status"] != "ready_for_visual_detection" {
		t.Fatalf("image_text_detect 失败: res=%+v err=%v", detectRes, err)
	}

	annRes, err := svc.imagePreparer.RenderImageAnnotation(context.Background(), agentdto.ImageAnnotationRenderRequest{
		UserID: "u1", ProjectID: "proj-1", RunID: "run-1", CallID: "call-ann", NodeID: "img-a", Snapshot: snap,
		Annotations: []agentdto.ImageAnnotationPoint{
			{Label: "替换右上角招牌文字", X: 0.75, Y: 0.25},
		},
	})
	if err != nil || annRes["ok"] != true || annRes["referenceResourceKey"] != "resource:res-ann-1" {
		t.Fatalf("image_annotation_render 失败: res=%+v err=%v", annRes, err)
	}
	if len(port.uploads) != 1 || port.uploads[0].width != 1024 || port.uploads[0].height != 768 {
		t.Fatalf("应上传 1024×768 标注覆层，实际 uploads=%d", len(port.uploads))
	}
	decoded, err := png.Decode(bytes.NewReader(port.uploads[0].data))
	if err != nil || decoded.Bounds().Dx() != 1024 || decoded.Bounds().Dy() != 768 {
		t.Fatalf("上传数据必须是合法 1024×768 PNG: err=%v", err)
	}
}
