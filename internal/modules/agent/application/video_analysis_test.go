package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/modules/agent/application/mediainspect"
	"strings"
	"sync"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

// scriptedVideo 模拟 canvas 视频会话的窗口取帧行为：默认每窗口按 1s/0.5s 间隔生成不同画面，
// 可按时间或窗口注入重复静帧、错误、无进展游标并记录原始来源、窗口与释放次数。
type scriptedVideo struct {
	mu           sync.Mutex
	durationMs   int64
	startErr     error
	startSources []agentdto.VideoAnalysisSource
	ended        []string
	windows      []agentdto.VideoFrameWindow
	frameCalls   int
	frame        func(timestampMs int64) ([]byte, string)
	frameErr     func(window agentdto.VideoFrameWindow, call int) error
	framesHook   func(window agentdto.VideoFrameWindow, call int) (agentdto.VideoFrameBatch, error)
	nextSession  int
}

func newScriptedVideo(durationMs int64) *scriptedVideo {
	return &scriptedVideo{durationMs: durationMs}
}

func (v *scriptedVideo) Start(_ context.Context, _ string, source agentdto.VideoAnalysisSource) (agentdto.VideoAnalysisSession, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.startSources = append(v.startSources, source)
	if v.startErr != nil {
		return agentdto.VideoAnalysisSession{}, v.startErr
	}
	v.nextSession++
	return agentdto.VideoAnalysisSession{ID: fmt.Sprintf("video-session-%d", v.nextSession), DurationMs: v.durationMs}, nil
}

func (v *scriptedVideo) Frames(ctx context.Context, _ string, _ string, window agentdto.VideoFrameWindow) (agentdto.VideoFrameBatch, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return agentdto.VideoFrameBatch{}, err
		}
	}
	v.mu.Lock()
	v.windows = append(v.windows, window)
	v.frameCalls++
	call := v.frameCalls
	frame := v.frame
	frameErr := v.frameErr
	hook := v.framesHook
	v.mu.Unlock()
	if hook != nil {
		return hook(window, call)
	}
	if frameErr != nil {
		if err := frameErr(window, call); err != nil {
			return agentdto.VideoFrameBatch{}, err
		}
	}
	if frame == nil {
		frame = func(timestampMs int64) ([]byte, string) {
			return []byte(fmt.Sprintf("frame-%d", timestampMs)), fmt.Sprintf("digest-%d", timestampMs)
		}
	}
	spacing := int64(1000)
	if window.Original {
		spacing = 100
	} else if window.Detailed {
		spacing = 500
	}
	frames := []agentdto.VideoFrame{}
	for ts := window.StartMs; ts < window.EndMs; ts += spacing {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return agentdto.VideoFrameBatch{}, err
			}
		}
		jpeg, digest := frame(ts)
		frames = append(frames, agentdto.VideoFrame{TimestampMs: ts, JPEG: jpeg, Digest: digest})
		if len(frames) >= 24 {
			break
		}
	}
	return agentdto.VideoFrameBatch{Frames: frames}, nil
}

func (v *scriptedVideo) End(_ string, sessionID string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ended = append(v.ended, sessionID)
}

func (v *scriptedVideo) snapshot() (starts []agentdto.VideoAnalysisSource, windows []agentdto.VideoFrameWindow, ended []string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]agentdto.VideoAnalysisSource(nil), v.startSources...),
		append([]agentdto.VideoFrameWindow(nil), v.windows...),
		append([]string(nil), v.ended...)
}

func configureVisionCatalog(catalog *fakeCatalog, maxImages int) {
	catalog.resolve = func(selection agentdto.ModelSelection, _ []string) (agentdto.ResolvedModelInfo, error) {
		info := defaultResolvedModel(selection)
		info.SupportsImages = true
		info.MaxImages = maxImages
		return info, nil
	}
}

func newVideoAnalysisService(t *testing.T, video agentdto.VideoAnalysisPort, configure func(*fakeCatalog)) (*Service, *fakeModelStep, *fakeCatalog, *fakeTurnUsage, *fakeCanvas, *fakeMedia) {
	t.Helper()
	ports, modelStep, catalog, canvas, media, _ := newTestPorts()
	ports.Workspace.Video = video
	usage := &fakeTurnUsage{}
	ports.Media.Usage = usage
	if configure != nil {
		configure(catalog)
	}
	return &Service{
		ports: ports,
		videoAnalyzer: &mediainspect.VideoAnalyzer{
			Canvas:    ports.Workspace.Canvas,
			Catalog:   ports.Media.Catalog,
			Video:     ports.Workspace.Video,
			ModelStep: modelStep,
			Usage:     ports.Media.Usage,
		},
	}, modelStep, catalog, usage, canvas, media
}

func videoAnalysisRequest() agentdto.MediaAnalyzeRequest {
	return agentdto.MediaAnalyzeRequest{
		UserID: "u1", ProjectID: "p1", RunID: "run-video-1", ConversationID: "c1", CallID: "call-video-1",
		NodeID: "v1", Question: "画面里有什么", Selection: agentdto.ModelSelection{LogicalModelID: "logical-1"},
		AgentTurnID: "turn-video-1", MaxCredits: 200,
	}
}

func videoModelJSON(text string, reviews ...map[string]any) string {
	payload := map[string]any{"text": text}
	if len(reviews) > 0 {
		payload["reviews"] = reviews
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func videoModelContent(input agentdto.ModelStepInput) []map[string]any {
	if len(input.Messages) == 0 {
		return nil
	}
	content, _ := input.Messages[0]["content"].([]map[string]any)
	return content
}

func videoModelFrameCount(input agentdto.ModelStepInput) int {
	count := 0
	for _, part := range videoModelContent(input) {
		if stringValue(part["type"]) == "image_url" {
			count++
		}
	}
	return count
}

func videoModelInputText(input agentdto.ModelStepInput) string {
	texts := []string{}
	for _, part := range videoModelContent(input) {
		if stringValue(part["type"]) == "text" {
			texts = append(texts, stringValue(part["text"]))
		}
	}
	return strings.Join(texts, "\n")
}

func inputIsReviewStep(input agentdto.ModelStepInput) bool {
	flag, _ := input.Metadata["videoAnalysisReview"].(bool)
	return flag
}

func TestVideoAnalysisCoversTailAfter48FramesAcrossBatches(t *testing.T) {
	video := newScriptedVideo(60000)
	video.frame = func(timestampMs int64) ([]byte, string) {
		if timestampMs >= 56000 {
			return []byte(fmt.Sprintf("tail-%d", timestampMs)), fmt.Sprintf("tail-digest-%d", timestampMs)
		}
		return []byte(fmt.Sprintf("frame-%d", timestampMs)), fmt.Sprintf("digest-%d", timestampMs)
	}
	svc, modelStep, _, _, _, media := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
		configureVisionCatalog(catalog, 8)
	})
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		content := videoModelInputText(input)
		if videoModelFrameCount(input) > 8 {
			t.Errorf("单批帧数超过视觉模型能力上限: %d", videoModelFrameCount(input))
		}
		text := "本批观察 " + input.IdempotencyKey
		if strings.Contains(content, "56000ms") || strings.Contains(content, "59000ms") {
			text = "尾部独有内容已观察"
		}
		return agentdto.ModelStepResult{Text: videoModelJSON(text), TaskID: "task-vision"}, nil
	}
	req := videoAnalysisRequest()
	result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), req)
	if err != nil {
		t.Fatalf("analyze failed: %v", err)
	}
	if result["ok"] != true || result["partial"] != false || result["stoppedReason"] != "completed" {
		t.Fatalf("全片覆盖结果异常: %+v", result)
	}
	if frames, _ := result["frames"].(int); frames != 60 {
		t.Fatalf("60 秒视频应观察全部 60 帧，实际 %v", result["frames"])
	}
	calls := modelStep.snapshot()
	if len(calls) < 15 {
		t.Fatalf("长视频必须跨多批覆盖尾部，模型调用仅 %d 次", len(calls))
	}
	if !strings.Contains(stringValue(result["text"]), "尾部独有内容已观察") {
		t.Fatalf("第 48 帧后的尾部内容未被观察: %s", stringValue(result["text"]))
	}
	observed, _ := result["observedRanges"].([]mediainspect.VideoRange)
	uncovered, _ := result["uncoveredRanges"].([]mediainspect.VideoRange)
	if len(observed) != 1 || observed[0] != (mediainspect.VideoRange{StartMs: 0, EndMs: 60000}) || len(uncovered) != 0 {
		t.Fatalf("覆盖区间错误: observed=%+v uncovered=%+v", observed, uncovered)
	}
	for _, call := range calls {
		if call.AgentTurnID != req.AgentTurnID || call.MaxCredits != req.MaxCredits || !call.Model.SupportsImages {
			t.Fatalf("模型步未携带可信轮次与视觉模型: %+v", call)
		}
		if call.IdempotencyKey == "" || call.ClientTaskID == "" || call.RunID != req.RunID {
			t.Fatalf("批次缺少稳定身份: %+v", call)
		}
	}
	if len(media.requests) != 0 {
		t.Fatalf("视频分析不得创建生成任务: %+v", media.requests)
	}
	_, windows, ended := video.snapshot()
	if len(ended) != 1 {
		t.Fatalf("会话未释放或重复释放: %v", ended)
	}
	for _, window := range windows {
		if window.Original {
			t.Fatalf("长区间不应按原始帧取帧: %+v", window)
		}
	}
}

func TestVideoAnalysisRepeatStaticFramesDeduplicateWithTimeline(t *testing.T) {
	video := newScriptedVideo(10000)
	video.frame = func(int64) ([]byte, string) { return []byte("static-jpeg"), "static-digest" }
	svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
		configureVisionCatalog(catalog, 4)
	})
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		content := videoModelInputText(input)
		if videoModelFrameCount(input) != 1 {
			t.Fatalf("重复静帧应去重为 1 张代表帧: frames=%d content=%s", videoModelFrameCount(input), content)
		}
		if !strings.Contains(content, "相同画面还出现在") {
			t.Fatalf("去重帧缺少重复时间映射: %s", content)
		}
		return agentdto.ModelStepResult{Text: videoModelJSON("静帧画面"), TaskID: "task-static"}, nil
	}
	result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != false || result["stoppedReason"] != "completed" {
		t.Fatalf("静帧结果异常: %+v", result)
	}
	if frames, _ := result["frames"].(int); frames != 3 {
		t.Fatalf("3 个窗口各 1 张去重帧，实际 frames=%v", result["frames"])
	}
	if duplicates, _ := result["duplicateFrames"].(int); duplicates != 7 {
		t.Fatalf("重复时间点统计错误: %v", result["duplicateFrames"])
	}
	if calls, _ := result["modelCalls"].(int); calls != 3 {
		t.Fatalf("重复静帧不应增加模型调用: %v", result["modelCalls"])
	}
	observed, _ := result["observedRanges"].([]mediainspect.VideoRange)
	if len(observed) != 1 || observed[0] != (mediainspect.VideoRange{StartMs: 0, EndMs: 10000}) {
		t.Fatalf("静帧覆盖区间不完整: %+v", observed)
	}
	_ = modelStep
}

func TestVideoAnalysisShortRangeUsesOriginalFrames(t *testing.T) {
	video := newScriptedVideo(5000)
	svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
		configureVisionCatalog(catalog, 8)
	})
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		if videoModelFrameCount(input) != 2 {
			t.Fatalf("200ms 原帧区间应收到 2 张原始帧: %d", videoModelFrameCount(input))
		}
		return agentdto.ModelStepResult{Text: videoModelJSON("短区间原帧观察"), TaskID: "task-original"}, nil
	}
	req := videoAnalysisRequest()
	req.StartMs, req.EndMs = 1000, 1200
	result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != false {
		t.Fatalf("短区间结果异常: %+v", result)
	}
	_, windows, _ := video.snapshot()
	if len(windows) != 1 || !windows[0].Original || windows[0].StartMs != 1000 || windows[0].EndMs != 1200 {
		t.Fatalf("短区间必须使用 original 取帧: %+v", windows)
	}
	observed, _ := result["observedRanges"].([]mediainspect.VideoRange)
	requested, _ := result["requestedRange"].(mediainspect.VideoRange)
	if requested != (mediainspect.VideoRange{StartMs: 1000, EndMs: 1200}) || len(observed) != 1 || observed[0] != requested {
		t.Fatalf("短区间请求/观察区间错误: requested=%+v observed=%+v", requested, observed)
	}
}

func TestVideoAnalysisMergesReviewsAndLimitsReReview(t *testing.T) {
	video := newScriptedVideo(10000)
	svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
		configureVisionCatalog(catalog, 8)
	})
	mainCalls := 0
	reviewCalls := 0
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		if inputIsReviewStep(input) {
			reviewCalls++
			return agentdto.ModelStepResult{
				Text:   videoModelJSON("复查细节", map[string]any{"startMs": 1000, "endMs": 1600}),
				TaskID: "task-review",
			}, nil
		}
		mainCalls++
		if mainCalls == 1 {
			raw, _ := json.Marshal(map[string]any{
				"text": "首批观察",
				"reviews": []map[string]any{
					{"startMs": 1000, "endMs": 1600},
					{"startMs": 1500, "endMs": 2000},
					{"startMs": 2000, "endMs": 2600},
					{"startMs": 0, "endMs": 5000},
					{"startMs": 1500, "endMs": 3500},
					{"startMs": "1000", "endMs": 1200},
					{"startMs": 3000, "endMs": 3200},
				},
				"toolCalls": []map[string]any{{"id": "evil", "name": "delete_node", "arguments": map[string]any{"nodeId": "n1"}}},
				"actions":   []map[string]any{{"tool": "generate_image", "arguments": map[string]any{"prompt": "x"}}},
			})
			return agentdto.ModelStepResult{Text: string(raw), TaskID: "task-main-1"}, nil
		}
		return agentdto.ModelStepResult{Text: videoModelJSON(fmt.Sprintf("主观察 %d", mainCalls)), TaskID: "task-main"}, nil
	}
	result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != false || result["stoppedReason"] != "completed" {
		t.Fatalf("复查结果异常: %+v", result)
	}
	if ignored, _ := result["ignoredReviews"].(int); ignored < 3 {
		t.Fatalf("越界/超长/非数字 reviews 必须被忽略: %v", result["ignoredReviews"])
	}
	reviews, _ := result["reviews"].([]map[string]any)
	if len(reviews) != 2 {
		t.Fatalf("合并后应复查 2 个区间: %+v", reviews)
	}
	first, second := reviews[0], reviews[1]
	if first["startMs"] != int64(1000) || first["endMs"] != int64(2600) || first["status"] != "reviewed" {
		t.Fatalf("重叠/相接 reviews 应合并复查: %+v", first)
	}
	if second["startMs"] != int64(3000) || second["endMs"] != int64(3200) || second["status"] != "reviewed" {
		t.Fatalf("独立合法复查区间错误: %+v", second)
	}
	if mainCalls != 3 || reviewCalls != 2 {
		t.Fatalf("复查不得递归或重复执行: main=%d review=%d", mainCalls, reviewCalls)
	}
	if calls, _ := result["modelCalls"].(int); calls != 5 {
		t.Fatalf("模型调用数与预期不符: %v", result["modelCalls"])
	}
	for _, call := range modelStep.snapshot() {
		if len(call.Tools) != 0 {
			t.Fatalf("模型返回的 reviews/toolCalls 不得作为通用工具调用暴露: %+v", call.Tools)
		}
	}
}

func TestVideoAnalysisReviewRangeAndBatchLimits(t *testing.T) {
	video := newScriptedVideo(20000)
	svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
		configureVisionCatalog(catalog, 8)
	})
	reviewCalls := 0
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		if inputIsReviewStep(input) {
			reviewCalls++
			return agentdto.ModelStepResult{Text: videoModelJSON("复查"), TaskID: "task-review"}, nil
		}
		content := videoModelInputText(input)
		start := int64(0)
		for _, candidate := range []int64{0, 4000, 8000, 12000, 16000} {
			if strings.Contains(content, fmt.Sprintf("本批观察片段：%dms", candidate)) {
				start = candidate
			}
		}
		return agentdto.ModelStepResult{Text: videoModelJSON("主观察",
			map[string]any{"startMs": start + 100, "endMs": start + 300},
			map[string]any{"startMs": start + 1000, "endMs": start + 1200},
		), TaskID: "task-main"}, nil
	}
	result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["stoppedReason"] != "completed" {
		t.Fatalf("主观察结果异常: %+v", result)
	}
	reviews, _ := result["reviews"].([]map[string]any)
	if len(reviews) != 10 {
		t.Fatalf("应合并列出 10 个复查目标: %d", len(reviews))
	}
	reviewed, skipped := 0, 0
	for _, entry := range reviews {
		if entry["status"] == "reviewed" {
			reviewed++
		}
		if entry["status"] == "skipped_limit" {
			skipped++
		}
	}
	if reviewed != 4 || reviewCalls != 4 || skipped != 6 {
		t.Fatalf("有限复查上限错误: reviewed=%d reviewCalls=%d skipped=%d", reviewed, reviewCalls, skipped)
	}
}

func TestVideoAnalysisTailFailuresReturnPartialAndCoverage(t *testing.T) {
	t.Run("model upstream failed at tail", func(t *testing.T) {
		video := newScriptedVideo(12000)
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		calls := 0
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			calls++
			if calls == 3 {
				return agentdto.ModelStepResult{ErrorCode: "upstream_failed", Error: "上游失败"}, nil
			}
			return agentdto.ModelStepResult{Text: videoModelJSON(fmt.Sprintf("观察 %d", calls)), TaskID: fmt.Sprintf("task-%d", calls)}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "upstream_failed" {
			t.Fatalf("尾段上游失败结果异常: %+v", result)
		}
		observed, _ := result["observedRanges"].([]mediainspect.VideoRange)
		uncovered, _ := result["uncoveredRanges"].([]mediainspect.VideoRange)
		if len(observed) != 1 || observed[0] != (mediainspect.VideoRange{StartMs: 0, EndMs: 8000}) {
			t.Fatalf("尾段失败前观察区间错误: %+v", observed)
		}
		if len(uncovered) != 1 || uncovered[0] != (mediainspect.VideoRange{StartMs: 8000, EndMs: 12000}) {
			t.Fatalf("尾段未覆盖区间错误: %+v", uncovered)
		}
		if !strings.Contains(stringValue(result["text"]), "观察 1") || strings.Contains(stringValue(result["text"]), "观察 3") {
			t.Fatalf("部分结果文本错误: %s", stringValue(result["text"]))
		}
		_, _, ended := video.snapshot()
		if len(ended) != 1 {
			t.Fatalf("尾段失败后会话未释放: %v", ended)
		}
	})

	t.Run("frame extraction failed at tail", func(t *testing.T) {
		video := newScriptedVideo(12000)
		video.frameErr = func(window agentdto.VideoFrameWindow, _ int) error {
			if window.StartMs >= 8000 {
				return errors.New("ffmpeg failed")
			}
			return nil
		}
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			return agentdto.ModelStepResult{Text: videoModelJSON("观察"), TaskID: "task"}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "frame_extraction_failed" {
			t.Fatalf("尾段取帧失败结果异常: %+v", result)
		}
		uncovered, _ := result["uncoveredRanges"].([]mediainspect.VideoRange)
		if len(uncovered) != 1 || uncovered[0] != (mediainspect.VideoRange{StartMs: 8000, EndMs: 12000}) {
			t.Fatalf("取帧失败未覆盖区间错误: %+v", uncovered)
		}
		_, _, ended := video.snapshot()
		if len(ended) != 1 {
			t.Fatalf("取帧失败后会话未释放: %v", ended)
		}
	})

	t.Run("no progress cursor stops incomplete", func(t *testing.T) {
		video := newScriptedVideo(8000)
		video.framesHook = func(window agentdto.VideoFrameWindow, _ int) (agentdto.VideoFrameBatch, error) {
			next := window.StartMs
			return agentdto.VideoFrameBatch{
				Frames: []agentdto.VideoFrame{{TimestampMs: window.StartMs, JPEG: []byte("jpeg"), Digest: "d"}},
				NextMs: &next,
			}, nil
		}
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			return agentdto.ModelStepResult{Text: videoModelJSON("观察"), TaskID: "task"}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != "incomplete" || result["stoppedReason"] != "incomplete" {
			t.Fatalf("无进展游标必须停止且不假成功: %+v", result)
		}
		uncovered, _ := result["uncoveredRanges"].([]mediainspect.VideoRange)
		if len(uncovered) != 1 || uncovered[0] != (mediainspect.VideoRange{StartMs: 0, EndMs: 8000}) {
			t.Fatalf("无进展游标未覆盖区间错误: %+v", uncovered)
		}
		_, _, ended := video.snapshot()
		if len(ended) != 1 {
			t.Fatalf("异常退出后会话未释放: %v", ended)
		}
	})
}

func TestVideoAnalysisBudgetExhaustionStopsWithPartialResult(t *testing.T) {
	t.Run("turn usage reaches positive cap", func(t *testing.T) {
		video := newScriptedVideo(12000)
		svc, modelStep, _, usage, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			if input.AgentTurnID != "turn-video-1" || input.MaxCredits != 200 {
				t.Fatalf("模型步缺少可信轮次预算: %+v", input)
			}
			usage.set(agentdto.TurnUsage{HeldCreditsMicrocredits: 200_000_000})
			return agentdto.ModelStepResult{Text: videoModelJSON("首批观察"), TaskID: "task-1"}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "budget_exhausted" {
			t.Fatalf("预算耗尽结果异常: %+v", result)
		}
		if calls, _ := result["modelCalls"].(int); calls != 1 {
			t.Fatalf("预算耗尽后不得继续调用模型: %d", calls)
		}
		observed, _ := result["observedRanges"].([]mediainspect.VideoRange)
		uncovered, _ := result["uncoveredRanges"].([]mediainspect.VideoRange)
		if len(observed) != 1 || observed[0] != (mediainspect.VideoRange{StartMs: 0, EndMs: 4000}) ||
			len(uncovered) != 1 || uncovered[0] != (mediainspect.VideoRange{StartMs: 4000, EndMs: 12000}) {
			t.Fatalf("预算耗尽区间错误: observed=%+v uncovered=%+v", observed, uncovered)
		}
	})

	t.Run("model step returns agent budget exceeded", func(t *testing.T) {
		video := newScriptedVideo(12000)
		svc, modelStep, _, _, _, media := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		calls := 0
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			calls++
			if calls == 2 {
				return agentdto.ModelStepResult{
					ErrorCode: string(kernel.ReasonAgentBudgetExceeded), Error: "本轮 Agent 积分预算不足",
				}, nil
			}
			return agentdto.ModelStepResult{Text: videoModelJSON("首批观察"), TaskID: "task-1"}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "budget_exhausted" {
			t.Fatalf("模型步预算拒绝结果异常: %+v", result)
		}
		if len(media.requests) != 0 {
			t.Fatalf("预算分析不得创建媒体生成任务或累计生成秒数: %+v", media.requests)
		}
	})

	t.Run("turn usage unavailable refuses paid steps when cap is positive", func(t *testing.T) {
		video := newScriptedVideo(8000)
		svc, modelStep, _, usage, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		usage.err = errors.New("usage db down")
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			t.Fatal("无法核实预算时不得发起模型步")
			return agentdto.ModelStepResult{}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != "budget_unavailable" {
			t.Fatalf("无法核实预算必须显式失败: %+v", result)
		}
		if len(modelStep.snapshot()) != 0 {
			t.Fatalf("不得在预算不可核实时提交模型步: %d", len(modelStep.snapshot()))
		}
	})
}

func TestVideoAnalysisVisionCapabilityIsValidated(t *testing.T) {
	t.Run("selected model without image support", func(t *testing.T) {
		video := newScriptedVideo(5000)
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			catalog.resolve = func(selection agentdto.ModelSelection, _ []string) (agentdto.ResolvedModelInfo, error) {
				info := defaultResolvedModel(selection)
				info.SupportsImages = false
				info.MaxImages = 0
				return info, nil
			}
		})
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != "vision_not_supported" {
			t.Fatalf("不支持视觉必须明确返回: %+v", result)
		}
		starts, _, _ := video.snapshot()
		if len(starts) != 0 || len(modelStep.snapshot()) != 0 {
			t.Fatalf("不支持视觉不得启动会话或调用模型: starts=%d calls=%d", len(starts), len(modelStep.snapshot()))
		}
	})

	t.Run("catalog has no vision model when selection empty", func(t *testing.T) {
		video := newScriptedVideo(5000)
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			catalog.textModels = []agentdto.ResolvedModelInfo{defaultResolvedModel(agentdto.ModelSelection{LogicalModelID: "text-only"})}
		})
		req := videoAnalysisRequest()
		req.Selection = agentdto.ModelSelection{}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != "vision_model_unavailable" {
			t.Fatalf("无可用视觉模型必须明确返回: %+v", result)
		}
		if len(modelStep.snapshot()) != 0 {
			t.Fatal("不得调用无视觉能力的模型")
		}
	})

	t.Run("empty selection picks first vision capable model", func(t *testing.T) {
		video := newScriptedVideo(4000)
		svc, modelStep, catalog, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			textOnly := defaultResolvedModel(agentdto.ModelSelection{LogicalModelID: "text-only"})
			vision := defaultResolvedModel(agentdto.ModelSelection{LogicalModelID: "vision-model"})
			vision.SupportsImages = true
			vision.MaxImages = 3
			catalog.textModels = []agentdto.ResolvedModelInfo{textOnly, vision}
		})
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			if input.Model.LogicalModelID != "vision-model" || videoModelFrameCount(input) > 3 {
				t.Fatalf("未按视觉模型上限分批: model=%+v frames=%d", input.Model, videoModelFrameCount(input))
			}
			return agentdto.ModelStepResult{Text: videoModelJSON("视觉模型观察"), TaskID: "task-v"}, nil
		}
		req := videoAnalysisRequest()
		req.Selection = agentdto.ModelSelection{}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), req)
		if err != nil || result["ok"] != true {
			t.Fatalf("视觉模型自动选择失败: %+v err=%v", result, err)
		}
		if len(catalog.resolves) != 0 {
			t.Fatalf("空选择不应按已选模型解析: %+v", catalog.resolves)
		}
	})
}

func TestVideoAnalysisCancellationAndTimeoutReleaseSession(t *testing.T) {
	t.Run("cancel during model step keeps observed prefix and ends session", func(t *testing.T) {
		video := newScriptedVideo(12000)
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			cancel()
			return agentdto.ModelStepResult{Text: videoModelJSON("取消前观察"), TaskID: "task-cancel"}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(ctx, videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "cancelled" {
			t.Fatalf("取消结果异常: %+v", result)
		}
		observed, _ := result["observedRanges"].([]mediainspect.VideoRange)
		if len(observed) != 1 || observed[0] != (mediainspect.VideoRange{StartMs: 0, EndMs: 4000}) {
			t.Fatalf("取消前观察区间丢失: %+v", observed)
		}
		_, _, ended := video.snapshot()
		if len(ended) != 1 {
			t.Fatalf("取消后会话未释放: %v", ended)
		}
	})

	t.Run("cancel before first batch returns failure and ends session", func(t *testing.T) {
		video := newScriptedVideo(4000)
		video.framesHook = func(window agentdto.VideoFrameWindow, _ int) (agentdto.VideoFrameBatch, error) {
			return agentdto.VideoFrameBatch{}, context.Canceled
		}
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != "cancelled" {
			t.Fatalf("取帧取消结果异常: %+v", result)
		}
		if len(modelStep.snapshot()) != 0 {
			t.Fatal("取消后不得调用模型")
		}
		_, _, ended := video.snapshot()
		if len(ended) != 1 {
			t.Fatalf("取消后会话未释放: %v", ended)
		}
	})

	t.Run("timeout during frame extraction", func(t *testing.T) {
		video := newScriptedVideo(8000)
		video.framesHook = func(window agentdto.VideoFrameWindow, _ int) (agentdto.VideoFrameBatch, error) {
			time.Sleep(30 * time.Millisecond)
			return agentdto.VideoFrameBatch{}, context.DeadlineExceeded
		}
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		result, err := svc.videoAnalyzer.AnalyzeVideo(ctx, videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != "timeout" || result["stoppedReason"] != "timeout" {
			t.Fatalf("超时结果异常: %+v", result)
		}
		if len(modelStep.snapshot()) != 0 {
			t.Fatal("超时后不得调用模型")
		}
		_, _, ended := video.snapshot()
		if len(ended) != 1 {
			t.Fatalf("超时后会话未释放: %v", ended)
		}
	})
}

func TestVideoAnalysisStorageKeyOnlyAndSourceValidation(t *testing.T) {
	t.Run("only storageKey is passed to canvas source resolution", func(t *testing.T) {
		video := newScriptedVideo(4000)
		svc, modelStep, _, _, canvas, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		canvas.project.Nodes = []map[string]any{{
			"id": "v1", "type": "video", "metadata": map[string]any{"storageKey": "resource:res-video-1"},
		}}
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			return agentdto.ModelStepResult{Text: videoModelJSON("仅 storageKey 视频观察"), TaskID: "task-sk"}, nil
		}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil || result["ok"] != true {
			t.Fatalf("仅 storageKey 视频分析失败: %+v err=%v", result, err)
		}
		starts, _, _ := video.snapshot()
		if len(starts) != 1 || starts[0].StorageKey != "resource:res-video-1" || starts[0].URL != "" {
			t.Fatalf("来源未传递 storageKey: %+v", starts)
		}
	})

	t.Run("temporary preview without storageKey is rejected", func(t *testing.T) {
		video := newScriptedVideo(4000)
		svc, modelStep, _, _, canvas, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		canvas.project.Nodes = []map[string]any{{
			"id": "v1", "type": "video", "metadata": map[string]any{"content": "blob:temporary-preview"},
		}}
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != "video_source_missing" {
			t.Fatalf("临时预览不可作为分析来源: %+v", result)
		}
		starts, _, _ := video.snapshot()
		if len(starts) != 0 || len(modelStep.snapshot()) != 0 {
			t.Fatal("无持久来源不得启动会话或调用模型")
		}
	})

	t.Run("canvas source error is surfaced with stable reason", func(t *testing.T) {
		video := newScriptedVideo(4000)
		video.startErr = kernel.NewBusinessError(kernel.ReasonCanvasVideoSourceUnavailable, "Go 无法直接读取该视频来源")
		svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
			configureVisionCatalog(catalog, 8)
		})
		result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["code"] != string(kernel.ReasonCanvasVideoSourceUnavailable) {
			t.Fatalf("来源不可用错误映射异常: %+v", result)
		}
		if len(modelStep.snapshot()) != 0 {
			t.Fatal("来源不可用不得调用模型")
		}
	})
}

func TestVideoAnalysisReplayAndConcurrencyDoNotResubmitModelSteps(t *testing.T) {
	video := newScriptedVideo(12000)
	svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
		configureVisionCatalog(catalog, 8)
	})
	var mu sync.Mutex
	submitted := map[string]int{}
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		mu.Lock()
		submitted[input.IdempotencyKey]++
		mu.Unlock()
		return agentdto.ModelStepResult{Text: videoModelJSON("观察 " + input.ClientTaskID), TaskID: "task-" + input.ClientTaskID}, nil
	}
	req := videoAnalysisRequest()
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), req)
			if err != nil || result["ok"] != true {
				t.Errorf("并发分析失败: result=%+v err=%v", result, err)
			}
		}()
	}
	wg.Wait()
	mu.Lock()
	uniqueKeys := len(submitted)
	mu.Unlock()
	// 12 秒视频按 4 秒窗口分为 3 批；并发重放必须复用相同批次幂等键，不产生两倍批次身份。
	if uniqueKeys != 3 {
		t.Fatalf("并发分析产生重复批次身份: unique=%d map=%v", uniqueKeys, submitted)
	}
	// 模拟进程重启/重复调用：同一 Run/Call 重放仍使用同一批次身份。
	modelCallsBefore := len(modelStep.snapshot())
	second, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), req)
	if err != nil || second["ok"] != true {
		t.Fatalf("重启重放失败: %+v err=%v", second, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(submitted) != uniqueKeys {
		t.Fatalf("重放不得产生新批次身份: before=%d after=%d", uniqueKeys, len(submitted))
	}
	if len(modelStep.snapshot()) <= modelCallsBefore {
		t.Fatal("重放应通过同一幂等键进入模型步，而非被静默省略")
	}
	for key, count := range submitted {
		if count < 2 {
			t.Fatalf("重放批次 %s 未使用相同幂等键: %v", key, submitted)
		}
	}
	_, _, ended := video.snapshot()
	if len(ended) != 3 {
		t.Fatalf("每次分析会话都应释放: %v", ended)
	}
}

func TestVideoAnalysisResultShapeMatchesFrontendFields(t *testing.T) {
	video := newScriptedVideo(4000)
	svc, modelStep, _, _, _, _ := newVideoAnalysisService(t, video, func(catalog *fakeCatalog) {
		configureVisionCatalog(catalog, 8)
	})
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: videoModelJSON("画面描述"), TaskID: "task-shape"}, nil
	}
	result, err := svc.videoAnalyzer.AnalyzeVideo(context.Background(), videoAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"ok", "durationMs", "requestedRange", "observedRanges", "uncoveredRanges",
		"partial", "stoppedReason", "frames", "duplicateFrames", "modelCalls",
		"observations", "reviews", "text",
	} {
		if _, exists := result[key]; !exists {
			t.Fatalf("结果缺少字段 %s: %+v", key, result)
		}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	requested, _ := decoded["requestedRange"].(map[string]any)
	if requested["startMs"] != float64(0) || requested["endMs"] != float64(4000) {
		t.Fatalf("请求区间字段错误: %+v", requested)
	}
	if decoded["partial"] != false || decoded["stoppedReason"] != "completed" || decoded["text"] == "" {
		t.Fatalf("前端展示字段错误: %+v", decoded)
	}
}
