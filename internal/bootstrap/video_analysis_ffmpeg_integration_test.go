package bootstrap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/bootstrap/agentadapters"
	agentapp "mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/canvas"
)

type realVideoCatalogStub struct {
	maxImages int
}

func (c realVideoCatalogStub) resolved() agentdto.ResolvedModelInfo {
	return agentdto.ResolvedModelInfo{LogicalModelID: "vision-model", ModelKey: "vision", SupportsImages: true, MaxImages: c.maxImages}
}
func (c realVideoCatalogStub) ResolveTextModel(context.Context, string, agentdto.ModelSelection, []string) (agentdto.ResolvedModelInfo, error) {
	return c.resolved(), nil
}
func (c realVideoCatalogStub) ListTextModels(context.Context, string) ([]agentdto.ResolvedModelInfo, error) {
	return []agentdto.ResolvedModelInfo{c.resolved()}, nil
}
func (realVideoCatalogStub) ListMediaModels(context.Context, string, string, string, string, []string) ([]map[string]any, error) {
	return nil, nil
}
func (realVideoCatalogStub) PreflightMedia(context.Context, string, map[string]any) (map[string]any, error) {
	return nil, nil
}
func (realVideoCatalogStub) GenerationConfig(context.Context, string, agentdto.ModelSelection) (map[string]any, error) {
	return nil, nil
}

type realVideoCanvasStub struct {
	nodes []map[string]any
}

func (c realVideoCanvasStub) GetProject(context.Context, string, string) (agentdto.CanvasProjectSnapshot, error) {
	return agentdto.CanvasProjectSnapshot{ID: "p1", Nodes: c.nodes}, nil
}
func (realVideoCanvasStub) ApplyOperations(context.Context, string, string, string, int64, []map[string]any) (agentdto.CanvasApplyResult, error) {
	return agentdto.CanvasApplyResult{}, nil
}
func (realVideoCanvasStub) ApplyOperationsWithSnapshot(context.Context, string, string, string, int64, []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	return agentdto.CanvasSemanticSnapshotResult{}, nil
}
func (realVideoCanvasStub) UndoSemanticSnapshot(context.Context, string, string, string, string, string, func(unit any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, nil
}
func (realVideoCanvasStub) RenameProject(context.Context, string, string, string) error { return nil }

type realVideoModelStepStub struct {
	mu      sync.Mutex
	calls   []agentdto.ModelStepInput
	execute func(ctx context.Context, call int, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error)
}

func (m *realVideoModelStepStub) ExecuteTextStep(ctx context.Context, input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
	m.mu.Lock()
	m.calls = append(m.calls, input)
	call := len(m.calls)
	m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return agentdto.ModelStepResult{}, err
	}
	if m.execute != nil {
		return m.execute(ctx, call, input)
	}
	raw, _ := json.Marshal(map[string]any{"text": "本批观察"})
	return agentdto.ModelStepResult{Text: string(raw), TaskID: fmt.Sprintf("task-%d", call)}, nil
}

func (m *realVideoModelStepStub) snapshot() []agentdto.ModelStepInput {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]agentdto.ModelStepInput(nil), m.calls...)
}

type realVideoTurnUsageStub struct {
	mu   sync.Mutex
	held int64
	err  error
}

func (u *realVideoTurnUsageStub) TurnUsage(context.Context, string, string) (agentdto.TurnUsage, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return agentdto.TurnUsage{HeldCreditsMicrocredits: u.held}, u.err
}
func (u *realVideoTurnUsageStub) setHeld(micro int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.held = micro
}

type recordingVideoAnalysisPort struct {
	inner agentdto.VideoAnalysisPort
	mu    sync.Mutex
	ids   []string
	ended []string
}

func (p *recordingVideoAnalysisPort) Start(ctx context.Context, userID string, source agentdto.VideoAnalysisSource) (agentdto.VideoAnalysisSession, error) {
	session, err := p.inner.Start(ctx, userID, source)
	if err == nil {
		p.mu.Lock()
		p.ids = append(p.ids, session.ID)
		p.mu.Unlock()
	}
	return session, err
}
func (p *recordingVideoAnalysisPort) Frames(ctx context.Context, userID, sessionID string, window agentdto.VideoFrameWindow) (agentdto.VideoFrameBatch, error) {
	return p.inner.Frames(ctx, userID, sessionID, window)
}
func (p *recordingVideoAnalysisPort) End(userID, sessionID string) {
	p.mu.Lock()
	p.ended = append(p.ended, sessionID)
	p.mu.Unlock()
	p.inner.End(userID, sessionID)
}
func (p *recordingVideoAnalysisPort) sessions() (started []string, ended []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.ids...), append([]string(nil), p.ended...)
}

type realVideoHarness struct {
	service *agentapp.Service
	step    *realVideoModelStepStub
	usage   *realVideoTurnUsageStub
	videos  *canvas.VideoAnalyses
	port    *recordingVideoAnalysisPort
	tempDir string
}

func (h *realVideoHarness) assertSessionReleased(t *testing.T) {
	t.Helper()
	started, ended := h.port.sessions()
	if len(started) != 1 || len(ended) != 1 || started[0] != ended[0] {
		t.Fatalf("视频分析会话未唯一释放: started=%v ended=%v", started, ended)
	}
	if _, err := h.port.Frames(context.Background(), "u1", started[0], agentdto.VideoFrameWindow{StartMs: 0, EndMs: 1000}); err == nil {
		t.Fatal("结束后仍能取帧")
	}
	entries, err := os.ReadDir(h.tempDir)
	if err != nil {
		t.Fatalf("读取临时目录失败: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "canvas-video-analysis-") {
			t.Fatalf("视频分析临时目录未释放: %s", entry.Name())
		}
	}
}

func newRealVideoHarness(t *testing.T, videoPath string, maxImages int) *realVideoHarness {
	t.Helper()
	ffmpeg := realFFmpegForBootstrapTest(t)
	tempRoot := t.TempDir()
	t.Setenv("TMPDIR", tempRoot)
	videos := canvas.NewVideoAnalyses(
		func(context.Context) (string, error) { return ffmpeg, nil },
		func(_ context.Context, _ string, _ string) (io.ReadCloser, error) {
			return os.Open(videoPath)
		},
	)
	t.Cleanup(videos.Close)
	port := &recordingVideoAnalysisPort{inner: agentadapters.VideoAnalysisAdapter{Videos: videos}}
	step := &realVideoModelStepStub{}
	usage := &realVideoTurnUsageStub{}
	service := agentapp.NewService(openTestStore(t), agentapp.Ports{
		Execution: agentapp.ExecutionPorts{ModelStep: step},
		Workspace: agentapp.WorkspacePorts{
			Canvas: realVideoCanvasStub{nodes: []map[string]any{{"id": "v1", "type": "video", "metadata": map[string]any{"storageKey": "resource:video-1"}}}},
			Video:  port,
		},
		Media: agentapp.MediaPorts{
			Catalog: realVideoCatalogStub{maxImages: maxImages},
			Usage:   usage,
		},
	}, agentapp.Config{}, nil, nil)
	return &realVideoHarness{service: service, step: step, usage: usage, videos: videos, port: port, tempDir: tempRoot}
}

func realAnalysisRequest() agentdto.MediaAnalyzeRequest {
	return agentdto.MediaAnalyzeRequest{
		UserID: "u1", ProjectID: "p1", RunID: "run-real-video", ConversationID: "c1", CallID: "call-real-video",
		NodeID: "v1", Question: "画面变化", Selection: agentdto.ModelSelection{LogicalModelID: "vision-model"},
		AgentTurnID: "turn-real-video", MaxCredits: 100,
	}
}

func realFFmpegForBootstrapTest(t *testing.T) string {
	t.Helper()
	candidates := []string{}
	if configured := strings.TrimSpace(os.Getenv("CANVAS_VIDEO_FFMPEG_PATH")); configured != "" {
		candidates = append(candidates, configured)
	}
	if found, err := exec.LookPath("ffmpeg"); err == nil {
		candidates = append(candidates, found)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return candidate
		}
	}
	if os.Getenv("CI") == "true" {
		t.Fatalf("CI 环境下未找到真实 ffmpeg，禁止跳过真实视频分析集成测试")
	}
	t.Skip("未找到真实 ffmpeg，跳过真实视频分析集成测试")
	return ""
}

func generateBootstrapVideo(t *testing.T, ffmpeg string, inputArgs []string, extra ...string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "input.mp4")
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	args = append(args, inputArgs...)
	args = append(args, extra...)
	args = append(args, "-c:v", "mpeg4", "-q:v", "3", "-pix_fmt", "yuv420p", "-movflags", "+faststart", target)
	if output, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("生成真实测试视频失败: %v\n%s", err, output)
	}
	return target
}

func bootstrapSolidVideo(t *testing.T, ffmpeg, color string, seconds, fps int) string {
	return generateBootstrapVideo(t, ffmpeg, []string{"-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=160x90:r=%d:d=%d", color, fps, seconds)})
}

func bootstrapTestsrcVideo(t *testing.T, ffmpeg string, seconds, fps int) string {
	return generateBootstrapVideo(t, ffmpeg, []string{"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=s=160x90:r=%d:d=%d", fps, seconds)})
}

func bootstrapTwoColorVideo(t *testing.T, ffmpeg, firstColor string, firstSeconds int, secondColor string, secondSeconds int) string {
	return generateBootstrapVideo(t, ffmpeg, []string{
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=160x90:r=1:d=%d", firstColor, firstSeconds),
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=160x90:r=1:d=%d", secondColor, secondSeconds),
	}, "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0")
}

func modelInputImageURLs(input agentdto.ModelStepInput) []string {
	content, _ := input.Messages[0]["content"].([]map[string]any)
	urls := []string{}
	for _, part := range content {
		if fmt.Sprint(part["type"]) != "image_url" {
			continue
		}
		meta, _ := part["image_url"].(map[string]any)
		url, _ := meta["url"].(string)
		urls = append(urls, strings.TrimPrefix(url, "data:image/jpeg;base64,"))
	}
	return urls
}

func modelInputText(input agentdto.ModelStepInput) string {
	content, _ := input.Messages[0]["content"].([]map[string]any)
	parts := []string{}
	for _, part := range content {
		if fmt.Sprint(part["type"]) == "text" {
			text, _ := part["text"].(string)
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func modelInputIsReview(input agentdto.ModelStepInput) bool {
	flag, _ := input.Metadata["videoAnalysisReview"].(bool)
	return flag
}

func averageJPEG(jpegBytes []byte) (int, int, int) {
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return 0, 0, 0
	}
	bounds := img.Bounds()
	var rs, gs, bs, count int
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 8 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 8 {
			r, g, b, _ := img.At(x, y).RGBA()
			rs += int(r >> 8)
			gs += int(g >> 8)
			bs += int(b >> 8)
			count++
		}
	}
	if count == 0 {
		return 0, 0, 0
	}
	return rs / count, gs / count, bs / count
}

func decodeModelJPEG(t *testing.T, encoded string) (int, int, int) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("模型输入帧不是有效 base64: %v", err)
	}
	return averageJPEG(raw)
}

func TestRealFFmpegVideoAnalysisTailAfter48FramesAcrossBatches(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	video := bootstrapTwoColorVideo(t, ffmpeg, "blue", 48, "red", 12)
	h := newRealVideoHarness(t, video, 8)
	redBatches := 0
	h.step.execute = func(_ context.Context, call int, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
		if modelInputIsReview(input) {
			return agentdto.ModelStepResult{Text: `{"text":"复查"}`, TaskID: fmt.Sprintf("task-%d", call)}, nil
		}
		urls := modelInputImageURLs(input)
		if len(urls) == 0 {
			t.Fatalf("模型批次缺少画面帧: call=%d", call)
		}
		r, g, b := decodeModelJPEG(t, urls[0])
		text := "蓝色画面"
		if r > 180 && g < 80 && b < 100 {
			redBatches++
			text = "第48帧后的尾部独有红色内容"
		}
		raw, _ := json.Marshal(map[string]any{"text": text})
		return agentdto.ModelStepResult{Text: string(raw), TaskID: fmt.Sprintf("task-%d", call)}, nil
	}
	result, err := h.service.VideoAnalyzer().AnalyzeVideo(context.Background(), realAnalysisRequest())
	if err != nil {
		t.Fatalf("analyze video: %v", err)
	}
	if result["ok"] != true || result["partial"] != false || result["stoppedReason"] != "completed" {
		t.Fatalf("长视频覆盖结果异常: %+v", result)
	}
	if calls := len(h.step.snapshot()); calls != 15 {
		t.Fatalf("60 秒视频应跨 15 个窗口/批次覆盖，实际 %d 次", calls)
	}
	if redBatches != 3 {
		t.Fatalf("第 48 秒后的 3 个尾部批次应观察到独有红色内容，实际 %d", redBatches)
	}
	if !strings.Contains(videoResultText(result["text"]), "尾部独有红色内容") {
		t.Fatalf("结果文本缺少尾部独有内容: %v", result["text"])
	}
	obs := fmt.Sprint(result["observedRanges"])
	if !strings.Contains(obs, "0") || !strings.Contains(obs, "60000") {
		t.Fatalf("未覆盖完整 0..60000ms: %s", obs)
	}
	if uncovered := fmt.Sprint(result["uncoveredRanges"]); uncovered != "[]" {
		t.Fatalf("完整覆盖不应有未覆盖区间: %s", uncovered)
	}
	for _, call := range h.step.snapshot() {
		if call.AgentTurnID != "turn-real-video" || call.MaxCredits != 100 || !call.Model.SupportsImages {
			t.Fatalf("模型步缺少可信轮次/视觉模型: %+v", call)
		}
	}
	h.assertSessionReleased(t)
}

// videoResultText 读取工具结果中的安全文本字段。
func videoResultText(value any) string {
	text, _ := value.(string)
	return text
}

func TestRealFFmpegVideoAnalysisStaticFramesDeduplicate(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	video := bootstrapSolidVideo(t, ffmpeg, "green", 10, 5)
	h := newRealVideoHarness(t, video, 4)
	h.step.execute = func(_ context.Context, call int, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
		urls := modelInputImageURLs(input)
		if len(urls) != 1 {
			t.Fatalf("重复静帧应去重为 1 张代表帧: call=%d frames=%d", call, len(urls))
		}
		if !strings.Contains(modelInputText(input), "相同画面还出现在") {
			t.Fatalf("静帧缺少重复时间映射: %s", modelInputText(input))
		}
		return agentdto.ModelStepResult{Text: `{"text":"静态画面"}`, TaskID: fmt.Sprintf("task-%d", call)}, nil
	}
	result, err := h.service.VideoAnalyzer().AnalyzeVideo(context.Background(), realAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != false || result["stoppedReason"] != "completed" {
		t.Fatalf("静帧去重结果异常: %+v", result)
	}
	if frames, _ := result["frames"].(int); frames != 3 {
		t.Fatalf("3 个窗口各 1 张去重代表帧，实际 frames=%v", result["frames"])
	}
	if duplicates, _ := result["duplicateFrames"].(int); duplicates != 7 {
		t.Fatalf("重复时间点统计错误: %v", result["duplicateFrames"])
	}
	if calls := len(h.step.snapshot()); calls != 3 {
		t.Fatalf("重复静帧不应增加模型调用: %d", calls)
	}
	h.assertSessionReleased(t)
}

func TestRealFFmpegVideoAnalysisShortRangeOriginalFrames(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	video := bootstrapTestsrcVideo(t, ffmpeg, 5, 10)
	h := newRealVideoHarness(t, video, 8)
	h.step.execute = func(_ context.Context, call int, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
		urls := modelInputImageURLs(input)
		if len(urls) != 2 {
			t.Fatalf("200ms 短区间应按 100ms 原帧取到 2 帧: call=%d frames=%d", call, len(urls))
		}
		if !strings.Contains(modelInputText(input), "1000ms–1200ms") {
			t.Fatalf("短区间批次范围错误: %s", modelInputText(input))
		}
		return agentdto.ModelStepResult{Text: `{"text":"短区间原帧观察"}`, TaskID: fmt.Sprintf("task-%d", call)}, nil
	}
	req := realAnalysisRequest()
	req.StartMs, req.EndMs = 1000, 1200
	result, err := h.service.VideoAnalyzer().AnalyzeVideo(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != false {
		t.Fatalf("短区间结果异常: %+v", result)
	}
	if fmt.Sprint(result["requestedRange"]) != "{1000 1200}" || fmt.Sprint(result["observedRanges"]) != "[{1000 1200}]" {
		t.Fatalf("短区间请求/观察范围错误: %+v", result)
	}
	h.assertSessionReleased(t)
}

func TestRealFFmpegVideoAnalysisReviewsMergeAndLimits(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	video := bootstrapTestsrcVideo(t, ffmpeg, 10, 10)
	h := newRealVideoHarness(t, video, 8)
	mainCalls, reviewCalls := 0, 0
	h.step.execute = func(_ context.Context, call int, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
		if modelInputIsReview(input) {
			reviewCalls++
			return agentdto.ModelStepResult{Text: `{"text":"复查细节"}`, TaskID: fmt.Sprintf("review-%d", call)}, nil
		}
		mainCalls++
		if mainCalls == 1 {
			raw, _ := json.Marshal(map[string]any{
				"text": "首批观察",
				"reviews": []map[string]any{
					{"startMs": 1000, "endMs": 1600},
					{"startMs": 1500, "endMs": 2000},
					{"startMs": 2000, "endMs": 2600},
					{"startMs": 3000, "endMs": 3200},
					{"startMs": 0, "endMs": 5000},
					{"startMs": "1000", "endMs": 1200},
				},
				"toolCalls": []map[string]any{{"id": "evil", "name": "delete_node"}},
			})
			return agentdto.ModelStepResult{Text: string(raw), TaskID: "task-main-1"}, nil
		}
		return agentdto.ModelStepResult{Text: `{"text":"主观察"}`, TaskID: fmt.Sprintf("task-main-%d", mainCalls)}, nil
	}
	result, err := h.service.VideoAnalyzer().AnalyzeVideo(context.Background(), realAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != false || result["stoppedReason"] != "completed" {
		t.Fatalf("复查结果异常: %+v", result)
	}
	if ignored, _ := result["ignoredReviews"].(int); ignored < 2 {
		t.Fatalf("越界/非数字 reviews 必须被忽略: %v", result["ignoredReviews"])
	}
	reviews, _ := result["reviews"].([]map[string]any)
	if len(reviews) != 2 {
		t.Fatalf("合并后应复查 2 个区间: %+v", reviews)
	}
	if reviews[0]["startMs"] != int64(1000) || reviews[0]["endMs"] != int64(2600) || reviews[0]["status"] != "reviewed" {
		t.Fatalf("重叠/相接 reviews 应合并复查: %+v", reviews[0])
	}
	if reviews[1]["startMs"] != int64(3000) || reviews[1]["endMs"] != int64(3200) || reviews[1]["status"] != "reviewed" {
		t.Fatalf("独立合法复查区间错误: %+v", reviews[1])
	}
	if mainCalls != 3 || reviewCalls != 2 {
		t.Fatalf("复查批次或主批次数量异常: main=%d review=%d", mainCalls, reviewCalls)
	}
	if fmt.Sprint(result["reviews"]) == "" || !strings.Contains(videoResultText(result["text"]), "复查细节") {
		t.Fatalf("结果缺少复查文本: %+v", result)
	}
	for _, call := range h.step.snapshot() {
		if len(call.Tools) != 0 {
			t.Fatalf("模型返回字段不得暴露为工具: %+v", call.Tools)
		}
	}
	h.assertSessionReleased(t)
}

func TestRealFFmpegVideoAnalysisTailFailureReturnsPartialCoverage(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	video := bootstrapTestsrcVideo(t, ffmpeg, 12, 1)
	h := newRealVideoHarness(t, video, 8)
	h.step.execute = func(_ context.Context, call int, input agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
		if call == 3 {
			return agentdto.ModelStepResult{ErrorCode: "upstream_failed", Error: "上游失败"}, nil
		}
		return agentdto.ModelStepResult{Text: fmt.Sprintf(`{"text":"观察 %d"}`, call), TaskID: fmt.Sprintf("task-%d", call)}, nil
	}
	result, err := h.service.VideoAnalyzer().AnalyzeVideo(context.Background(), realAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "upstream_failed" {
		t.Fatalf("尾段失败结果异常: %+v", result)
	}
	if fmt.Sprint(result["observedRanges"]) != "[{0 8000}]" || fmt.Sprint(result["uncoveredRanges"]) != "[{8000 12000}]" {
		t.Fatalf("尾段失败覆盖区间错误: observed=%v uncovered=%v", result["observedRanges"], result["uncoveredRanges"])
	}
	if text := videoResultText(result["text"]); !strings.Contains(text, "观察 1") || strings.Contains(text, "观察 3") {
		t.Fatalf("部分结果文本错误: %s", text)
	}
	h.assertSessionReleased(t)
}

func TestRealFFmpegVideoAnalysisBudgetExhaustedKeepsPartialResult(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	video := bootstrapTestsrcVideo(t, ffmpeg, 12, 1)
	h := newRealVideoHarness(t, video, 8)
	h.usage.setHeld(0)
	h.step.execute = func(_ context.Context, call int, _ agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
		h.usage.setHeld(100_000_000)
		return agentdto.ModelStepResult{Text: `{"text":"首批观察"}`, TaskID: fmt.Sprintf("task-%d", call)}, nil
	}
	result, err := h.service.VideoAnalyzer().AnalyzeVideo(context.Background(), realAnalysisRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "budget_exhausted" {
		t.Fatalf("预算耗尽结果异常: %+v", result)
	}
	if calls := len(h.step.snapshot()); calls != 1 {
		t.Fatalf("预算耗尽后不得继续调用模型: %d", calls)
	}
	if fmt.Sprint(result["observedRanges"]) != "[{0 4000}]" || fmt.Sprint(result["uncoveredRanges"]) != "[{4000 12000}]" {
		t.Fatalf("预算耗尽区间错误: observed=%v uncovered=%v", result["observedRanges"], result["uncoveredRanges"])
	}
	h.assertSessionReleased(t)
}

func TestRealFFmpegVideoAnalysisCancelAndTimeoutReleaseSession(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	t.Run("cancel after first batch keeps observed prefix", func(t *testing.T) {
		video := bootstrapTestsrcVideo(t, ffmpeg, 12, 1)
		h := newRealVideoHarness(t, video, 8)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		h.step.execute = func(_ context.Context, call int, _ agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
			cancel()
			return agentdto.ModelStepResult{Text: `{"text":"取消前观察"}`, TaskID: fmt.Sprintf("task-%d", call)}, nil
		}
		result, err := h.service.VideoAnalyzer().AnalyzeVideo(ctx, realAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != true || result["partial"] != true || result["stoppedReason"] != "cancelled" {
			t.Fatalf("取消结果异常: %+v", result)
		}
		if fmt.Sprint(result["observedRanges"]) != "[{0 4000}]" {
			t.Fatalf("取消前观察区间丢失: %+v", result["observedRanges"])
		}
		h.assertSessionReleased(t)
	})

	t.Run("timeout during model step releases session", func(t *testing.T) {
		video := bootstrapTestsrcVideo(t, ffmpeg, 4, 1)
		h := newRealVideoHarness(t, video, 8)
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		h.step.execute = func(stepCtx context.Context, _ int, _ agentdto.ModelStepInput) (agentdto.ModelStepResult, error) {
			select {
			case <-stepCtx.Done():
				return agentdto.ModelStepResult{}, stepCtx.Err()
			}
		}
		result, err := h.service.VideoAnalyzer().AnalyzeVideo(ctx, realAnalysisRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result["ok"] != false || result["stoppedReason"] != "timeout" || result["code"] != "timeout" {
			t.Fatalf("超时结果异常: %+v", result)
		}
		if fmt.Sprint(result["uncoveredRanges"]) != "[{0 4000}]" {
			t.Fatalf("超时未覆盖区间错误: %+v", result["uncoveredRanges"])
		}
		h.assertSessionReleased(t)
	})
}
