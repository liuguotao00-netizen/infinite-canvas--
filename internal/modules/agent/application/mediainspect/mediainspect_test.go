package mediainspect

import (
	"context"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

type stubCanvas struct {
	project agentdto.CanvasProjectSnapshot
}

func (s *stubCanvas) GetProject(context.Context, string, string) (agentdto.CanvasProjectSnapshot, error) {
	return s.project, nil
}
func (s *stubCanvas) ApplyOperations(context.Context, string, string, string, int64, []map[string]any) (agentdto.CanvasApplyResult, error) {
	return agentdto.CanvasApplyResult{}, nil
}
func (s *stubCanvas) ApplyOperationsWithSnapshot(context.Context, string, string, string, int64, []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	return agentdto.CanvasSemanticSnapshotResult{}, nil
}
func (s *stubCanvas) UndoSemanticSnapshot(context.Context, string, string, string, string, string, func(unit any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, nil
}
func (s *stubCanvas) RenameProject(context.Context, string, string, string) error { return nil }

type stubCatalog struct {
	model agentdto.ResolvedModelInfo
}

func (s *stubCatalog) ResolveTextModel(context.Context, string, agentdto.ModelSelection, []string) (agentdto.ResolvedModelInfo, error) {
	return s.model, nil
}
func (s *stubCatalog) ListTextModels(context.Context, string) ([]agentdto.ResolvedModelInfo, error) {
	return []agentdto.ResolvedModelInfo{s.model}, nil
}
func (s *stubCatalog) ListMediaModels(context.Context, string, string, string, string, []string) ([]map[string]any, error) {
	return nil, nil
}
func (s *stubCatalog) PreflightMedia(context.Context, string, map[string]any) (map[string]any, error) {
	return nil, nil
}
func (s *stubCatalog) GenerationConfig(context.Context, string, agentdto.ModelSelection) (map[string]any, error) {
	return nil, nil
}

type stubVideoPort struct {
	durationMs int64
	framesFn   func(window agentdto.VideoFrameWindow) (agentdto.VideoFrameBatch, error)
	ended      bool
}

func (s *stubVideoPort) Start(context.Context, string, agentdto.VideoAnalysisSource) (agentdto.VideoAnalysisSession, error) {
	return agentdto.VideoAnalysisSession{ID: "sess-1", DurationMs: s.durationMs}, nil
}
func (s *stubVideoPort) Frames(_ context.Context, _, _ string, window agentdto.VideoFrameWindow) (agentdto.VideoFrameBatch, error) {
	return s.framesFn(window)
}
func (s *stubVideoPort) End(string, string) { s.ended = true }

type stubModelStep struct {
	fn func(ctx context.Context, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error)
}

func (s *stubModelStep) ExecuteTextStep(ctx context.Context, input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
	return s.fn(ctx, input)
}

type stubPreparePort struct {
	meta     agentdto.ResourceMeta
	uploaded agentdto.ResourceMeta
}

func (s *stubPreparePort) InspectResource(context.Context, string, string) (agentdto.ResourceMeta, error) {
	return s.meta, nil
}
func (s *stubPreparePort) UploadAnnotationPNG(context.Context, string, string, []byte, int, int, string) (agentdto.ResourceMeta, error) {
	return s.uploaded, nil
}

func TestVideoAnalyzerModelStepNilGuard(t *testing.T) {
	analyzer := &VideoAnalyzer{
		Canvas: &stubCanvas{project: agentdto.CanvasProjectSnapshot{
			ID: "p1",
			Nodes: []map[string]any{{
				"id": "v1", "type": "video", "metadata": map[string]any{"storageKey": "resource:r1"},
			}},
		}},
		Catalog:   &stubCatalog{model: agentdto.ResolvedModelInfo{SupportsImages: true, MaxImages: 4}},
		Video:     &stubVideoPort{durationMs: 4000},
		ModelStep: nil,
	}
	res, err := analyzer.AnalyzeVideo(context.Background(), agentdto.MediaAnalyzeRequest{
		UserID: "u1", ProjectID: "p1", NodeID: "v1", Question: "描述画面",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res["ok"] != false || res["code"] != "video_analysis_unavailable" {
		t.Fatalf("expected video_analysis_unavailable when ModelStep is nil, got %+v", res)
	}
}

func TestVideoBatchAccumulatorAlignsCoverStartToWindowStart(t *testing.T) {
	acc := newVideoBatchAccumulator(2, 1000)
	if flushed := acc.add(1350, []byte("f1"), "d1"); flushed != nil {
		t.Fatalf("unexpected flush on first frame")
	}
	flushed := acc.finish(4000)
	if flushed == nil {
		t.Fatal("expected pending batch")
	}
	if flushed.startMs != 1000 || flushed.endMs != 4000 {
		t.Fatalf("expected [1000, 4000], got [%d, %d]", flushed.startMs, flushed.endMs)
	}
}

func TestVideoAnalyzerRunReviewsBreaksOnCancelAndSyncsStoppedReason(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	videoPort := &stubVideoPort{
		durationMs: 3000,
		framesFn: func(window agentdto.VideoFrameWindow) (agentdto.VideoFrameBatch, error) {
			return agentdto.VideoFrameBatch{
				Frames: []agentdto.VideoFrame{{TimestampMs: window.StartMs + 200, JPEG: []byte("jpg"), Digest: "d1"}},
			}, nil
		},
	}
	analyzer := &VideoAnalyzer{
		Canvas: &stubCanvas{project: agentdto.CanvasProjectSnapshot{
			ID: "p1",
			Nodes: []map[string]any{{
				"id": "v1", "type": "video", "metadata": map[string]any{"storageKey": "resource:r1"},
			}},
		}},
		Catalog: &stubCatalog{model: agentdto.ResolvedModelInfo{SupportsImages: true, MaxImages: 4}},
		Video:   videoPort,
		ModelStep: &stubModelStep{fn: func(stepCtx context.Context, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
			calls++
			if calls == 1 {
				// 主分析返回 2 个复查区间
				return agentdto.ModelStepResult{
					Text: `{"text":"主观察","reviews":[{"startMs":0,"endMs":500},{"startMs":1000,"endMs":1500}]}`,
				}, nil
			}
			// 第一次复查触发取消
			cancel()
			return agentdto.ModelStepResult{}, context.Canceled
		}},
	}
	res, err := analyzer.AnalyzeVideo(ctx, agentdto.MediaAnalyzeRequest{
		UserID: "u1", ProjectID: "p1", NodeID: "v1", Question: "查看细节",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !videoPort.ended {
		t.Fatal("expected video session End() to be called")
	}
	if res["stoppedReason"] != videoStopCancelled {
		t.Fatalf("expected stoppedReason=cancelled, got %v (full=%+v)", res["stoppedReason"], res)
	}
	if calls != 2 {
		t.Fatalf("expected review loop to break immediately on cancel (calls=2), got calls=%d", calls)
	}
}

func TestImagePreparerAndVisualContextHelpers(t *testing.T) {
	preparer := &ImagePreparer{
		Canvas: &stubCanvas{project: agentdto.CanvasProjectSnapshot{
			ID: "p1",
			Nodes: []map[string]any{{
				"id": "img-1", "type": "image", "title": "海报", "width": 512.0, "height": 512.0,
				"metadata": map[string]any{"status": "success", "storageKey": "resource:res-1"},
			}},
		}},
		Prepare: &stubPreparePort{
			meta:     agentdto.ResourceMeta{Status: "ready", MimeType: "image/png", Width: 512, Height: 512, Bytes: 2048},
			uploaded: agentdto.ResourceMeta{ID: "ann-1", StorageKey: "resource:ann-1"},
		},
	}

	res, staged, err := preparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
		UserID: "u1", ProjectID: "p1", CallID: "call-1",
		NodeIDs: []string{"img-1"}, Purpose: "检查构图",
		Model: agentdto.ResolvedModelInfo{SupportsImages: true, MaxImages: 4},
	})
	if err != nil || res["ok"] != true || len(staged) != 1 {
		t.Fatalf("InspectCanvasImages failed: res=%+v staged=%+v err=%v", res, staged, err)
	}

	detectRes, err := preparer.PrepareImageTextDetect(context.Background(), agentdto.ImageTextDetectRequest{
		UserID: "u1", ProjectID: "p1", NodeID: "img-1",
	})
	if err != nil || detectRes["ok"] != true || detectRes["status"] != "ready_for_visual_detection" {
		t.Fatalf("PrepareImageTextDetect failed: res=%+v err=%v", detectRes, err)
	}

	renderRes, err := preparer.RenderImageAnnotation(context.Background(), agentdto.ImageAnnotationRenderRequest{
		UserID: "u1", ProjectID: "p1", RunID: "r1", CallID: "c2", NodeID: "img-1",
		Annotations: []agentdto.ImageAnnotationPoint{{Label: "主体", X: 0.5, Y: 0.5}},
	})
	if err != nil || renderRes["ok"] != true || renderRes["referenceResourceKey"] != "resource:ann-1" {
		t.Fatalf("RenderImageAnnotation failed: res=%+v err=%v", renderRes, err)
	}

	// 验证视觉上下文注入辅助函数
	messages := []map[string]any{
		{"role": "assistant", "toolCalls": []map[string]any{{"id": "call-1", "name": "canvas_inspect_image"}}},
		{"role": "tool", "toolCallId": "call-1", "content": `{"ok":true}`},
	}
	byCall := CollectInspectionsByCallID(nil, staged)
	injected, mask := InjectInspectedImageMessages(messages, byCall, 4)
	if len(injected) != 3 || !mask[2] {
		t.Fatalf("expected 1 injected user visual message at index 2, len=%d mask=%+v", len(injected), mask)
	}
	if !CanonicalMessagesContainImages(injected) {
		t.Fatal("expected injected messages to contain image_url")
	}
}
