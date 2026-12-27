package bootstrap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"

	"mfncanvas/internal/modules/canvas"
	storageapp "mfncanvas/internal/modules/storage/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

func writeBootstrapFakeVideoFFmpeg(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-ffmpeg")
	script := `#!/bin/sh
mode="frames"
for arg in "$@"; do
  if [ "$arg" = "null" ]; then mode="probe"; fi
done
if [ "$mode" = "probe" ]; then
  printf '  Duration: 00:00:05.00, start: 0.000000, bitrate: 1 kb/s\n' >&2
  exit 0
fi
filter=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-vf" ]; then filter="$arg"; fi
  prev="$arg"
done
start=$(printf '%s' "$filter" | sed -n 's/.*trim=start=\([0-9][0-9]*\)ms:end=\([0-9][0-9]*\)ms.*/\1/p')
end=$(printf '%s' "$filter" | sed -n 's/.*trim=start=\([0-9][0-9]*\)ms:end=\([0-9][0-9]*\)ms.*/\2/p')
limit=$(printf '%s' "$filter" | sed -n 's/.*trim=end_frame=\([0-9][0-9]*\).*/\1/p')
if [ -z "$start" ] || [ -z "$end" ]; then
  printf 'invalid filter: %s\n' "$filter" >&2
  exit 1
fi
if [ -z "$limit" ]; then limit=1000; fi
t=$start
n=0
while [ "$t" -lt "$end" ] && [ "$n" -lt "$limit" ]; do
  pts=$((t * 1000))
  printf '%s\r\n' '--canvas_frame'
  printf '%s\r\n' 'Content-Type: image/jpeg'
  printf '%s\r\n' 'Content-Length: 4'
  printf '\r\n'
  printf '\377\330\377\331'
  printf '\r\n'
  printf 'n: %d pts: %d pts_time: 0.1\n' "$n" "$pts" >&2
  n=$((n + 1))
  t=$((t + 100))
done
printf '%s\r\n' '--canvas_frame--'
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

type bootstrapVideoEnvelope struct {
	Code   int             `json:"code"`
	Reason string          `json:"reason"`
	Data   json.RawMessage `json:"data"`
	Msg    string          `json:"msg"`
}

func bootstrapVideoRequest(t *testing.T, ctx context.Context, form func(*multipart.Writer)) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	form(writer)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/canvas/video-analysis", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req.WithContext(ctx)
}

func bootstrapVideoFileRequest(t *testing.T, ctx context.Context, content string) *http.Request {
	return bootstrapVideoRequest(t, ctx, func(writer *multipart.Writer) {
		part, err := writer.CreateFormFile("file", "clip.mp4")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	})
}

func decodeBootstrapVideoEnvelope(t *testing.T, rec *httptest.ResponseRecorder) bootstrapVideoEnvelope {
	t.Helper()
	var envelope bootstrapVideoEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode envelope: %v body=%s", err, rec.Body.String())
	}
	return envelope
}

// TestCanvasVideoAnalysisIndependentHTTPWithoutAgent 在不调用 wireAgent、不启动 Agent worker 的业务栈上
// 通过 bootstrap 实际绑定的独立 HTTP 接口完成创建、分段取帧、关闭、重复关闭与资源归属校验，
// 并确认取帧不会创建模型任务或账单。
func TestCanvasVideoAnalysisIndependentHTTPWithoutAgent(t *testing.T) {
	prevDataDir := config.Cfg.DataDir
	prevFFmpeg := config.Cfg.CanvasVideoFFmpegPath
	prevRedisAddr := config.Cfg.RedisAddr
	prevRedisPrefix := config.Cfg.RedisPrefix
	prevRedisPassword := config.Cfg.RedisPassword
	prevRedisDB := config.Cfg.RedisDB
	t.Cleanup(func() {
		config.Cfg.DataDir = prevDataDir
		config.Cfg.CanvasVideoFFmpegPath = prevFFmpeg
		config.Cfg.RedisAddr = prevRedisAddr
		config.Cfg.RedisPrefix = prevRedisPrefix
		config.Cfg.RedisPassword = prevRedisPassword
		config.Cfg.RedisDB = prevRedisDB
	})
	config.Cfg.DataDir = t.TempDir()
	config.Cfg.CanvasVideoFFmpegPath = writeBootstrapFakeVideoFFmpeg(t)
	redisServer := miniredis.RunT(t)
	config.Cfg.RedisAddr = redisServer.Addr()
	config.Cfg.RedisPrefix = "e1-video-test"
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0
	redisManager := platformredis.NewManager()
	t.Cleanup(func() { _ = redisManager.Close() })

	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	videos := newCanvasVideoAnalyses(store, storageapp.MediaClient{Pool: env.pool}, env.storage)
	t.Cleanup(videos.Close)
	projects := testProjectsForEnv(env)
	storageHTTP := bindStorageHTTP(env.storage)
	endpoints := bindCanvasHTTP(store, env.storage, env.generation, projects, videos, storageHTTP, redisManager)

	ownerID := "e1-video-owner"
	otherID := "e1-video-other"
	ownerCtx := canvasTestContext(ownerID)
	otherCtx := canvasTestContext(otherID)

	// 1) 独立 multipart 上传创建会话。
	rec := httptest.NewRecorder()
	endpoints.StartCanvasVideoAnalysis(rec, bootstrapVideoFileRequest(t, ownerCtx, "video-bytes"))
	if rec.Code != http.StatusOK {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var session canvas.CanvasVideoAnalysis
	envelope := decodeBootstrapVideoEnvelope(t, rec)
	if envelope.Code != 0 || json.Unmarshal(envelope.Data, &session) != nil || session.ID == "" || session.DurationMs != 5000 {
		t.Fatalf("create envelope=%+v session=%+v", envelope, session)
	}

	// 2) 按游标连续取帧：第一段返回 nextMs，第二段从游标继续。
	framesURL := "/api/v1/canvas/video-analysis/" + session.ID + "/frames"
	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":0,"endMs":4000,"detailed":true}`)).WithContext(ownerCtx), session.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("frames first status=%d body=%s", rec.Code, rec.Body.String())
	}
	var firstBatch struct {
		Frames []struct {
			TimestampMs int64  `json:"timestampMs"`
			JPEG        string `json:"jpeg"`
			Digest      string `json:"digest"`
		} `json:"frames"`
		NextMs *int64 `json:"nextMs"`
	}
	if err := json.Unmarshal(decodeBootstrapVideoEnvelope(t, rec).Data, &firstBatch); err != nil {
		t.Fatal(err)
	}
	if len(firstBatch.Frames) != 24 || firstBatch.NextMs == nil || *firstBatch.NextMs != 2400 ||
		firstBatch.Frames[0].TimestampMs != 0 || firstBatch.Frames[0].JPEG == "" || firstBatch.Frames[0].Digest == "" {
		t.Fatalf("first batch frames=%d next=%v first=%+v", len(firstBatch.Frames), firstBatch.NextMs, firstBatch.Frames[0])
	}
	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL,
		strings.NewReader(`{"startMs":2400,"endMs":4000,"detailed":true,"previousFrameUs":2300000}`)).WithContext(ownerCtx), session.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("frames second status=%d body=%s", rec.Code, rec.Body.String())
	}
	var secondBatch struct {
		Frames []struct {
			TimestampMs int64 `json:"timestampMs"`
		} `json:"frames"`
		NextMs *int64 `json:"nextMs"`
	}
	if err := json.Unmarshal(decodeBootstrapVideoEnvelope(t, rec).Data, &secondBatch); err != nil {
		t.Fatal(err)
	}
	if len(secondBatch.Frames) != 16 || secondBatch.NextMs != nil || secondBatch.Frames[0].TimestampMs != 2400 || secondBatch.Frames[15].TimestampMs != 3900 {
		t.Fatalf("second batch=%+v", secondBatch)
	}

	// 非法区间在独立 HTTP 接口返回 400 invalid_argument。
	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":-1,"endMs":4000}`)).WithContext(ownerCtx), session.ID)
	if rec.Code != http.StatusBadRequest || decodeBootstrapVideoEnvelope(t, rec).Reason != "invalid_argument" {
		t.Fatalf("invalid window status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3) 其他用户不能访问本会话取帧；主动关闭后本人再次取帧返回 404，重复关闭仍幂等成功。
	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":0,"endMs":1000}`)).WithContext(otherCtx), session.ID)
	if rec.Code != http.StatusNotFound || decodeBootstrapVideoEnvelope(t, rec).Reason != "not_found" {
		t.Fatalf("foreign session frames status=%d body=%s", rec.Code, rec.Body.String())
	}
	for range 2 {
		rec = httptest.NewRecorder()
		endpoints.CloseCanvasVideoAnalysis(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/canvas/video-analysis/"+session.ID, nil).WithContext(ownerCtx), session.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("close status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":0,"endMs":1000}`)).WithContext(ownerCtx), session.ID)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("frames after close status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4) 站内资源 URL 来源校验归属：本人可用，其他用户返回 424 且不创建会话。
	resource := &storagedto.Resource{
		ID: uuid.NewString(), UserID: ownerID, Kind: "video", Status: storagedto.ResourceStatusReady,
		Provider: "local", MimeType: "video/mp4", Size: int64(len("video-data")),
		ObjectKey: "users/" + ownerID + "/video/" + uuid.NewString() + ".mp4",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := storagesvc.PutLocalObject(resource.ObjectKey, []byte("video-data")); err != nil {
		t.Fatal(err)
	}
	if err := storagerepository.NewStore(store).CreateResource(resource); err != nil {
		t.Fatal(err)
	}
	rawURL := "/api/resources/" + resource.ID + "/file"
	rec = httptest.NewRecorder()
	endpoints.StartCanvasVideoAnalysis(rec, bootstrapVideoRequest(t, ownerCtx, func(writer *multipart.Writer) {
		_ = writer.WriteField("url", rawURL)
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("owner resource url status=%d body=%s", rec.Code, rec.Body.String())
	}
	var urlSession canvas.CanvasVideoAnalysis
	if err := json.Unmarshal(decodeBootstrapVideoEnvelope(t, rec).Data, &urlSession); err != nil || urlSession.ID == "" {
		t.Fatalf("owner resource session=%+v err=%v", urlSession, err)
	}
	rec = httptest.NewRecorder()
	endpoints.CloseCanvasVideoAnalysis(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/canvas/video-analysis/"+urlSession.ID, nil).WithContext(ownerCtx), urlSession.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("close resource session status=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	endpoints.StartCanvasVideoAnalysis(rec, bootstrapVideoRequest(t, otherCtx, func(writer *multipart.Writer) {
		_ = writer.WriteField("url", rawURL)
	}))
	if rec.Code != http.StatusFailedDependency || decodeBootstrapVideoEnvelope(t, rec).Reason != "canvas_video_source_unavailable" {
		t.Fatalf("foreign resource url status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5) 取帧不触发模型任务、账单或 Agent 持久化。
	for _, table := range []string{"tasks", "billing_orders", "agent_runs", "agent_action_intents", "agent_waiting_calls"} {
		var count int64
		if err := store.Table(table).Where("user_id = ?", ownerID).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("video analysis must not create %s rows: count=%d err=%v", table, count, err)
		}
	}
}

// TestCanvasVideoAnalysisIndependentHTTPRealFFmpeg 用真实 FFmpeg 路径（CANVAS_VIDEO_FFMPEG_PATH 配置经
// MediaClient.PrepareCanvasVideoFFmpeg 解析）完成独立 HTTP 创建、连续取帧、关闭/释放与会话隔离验证，
// 同时确认取帧不依赖 Agent、不创建任务/账单。
func TestCanvasVideoAnalysisIndependentHTTPRealFFmpeg(t *testing.T) {
	ffmpeg := realFFmpegForBootstrapTest(t)
	prevDataDir := config.Cfg.DataDir
	prevFFmpeg := config.Cfg.CanvasVideoFFmpegPath
	prevRedisAddr := config.Cfg.RedisAddr
	prevRedisPrefix := config.Cfg.RedisPrefix
	prevRedisPassword := config.Cfg.RedisPassword
	prevRedisDB := config.Cfg.RedisDB
	t.Cleanup(func() {
		config.Cfg.DataDir = prevDataDir
		config.Cfg.CanvasVideoFFmpegPath = prevFFmpeg
		config.Cfg.RedisAddr = prevRedisAddr
		config.Cfg.RedisPrefix = prevRedisPrefix
		config.Cfg.RedisPassword = prevRedisPassword
		config.Cfg.RedisDB = prevRedisDB
	})
	config.Cfg.DataDir = t.TempDir()
	config.Cfg.CanvasVideoFFmpegPath = ffmpeg
	redisServer := miniredis.RunT(t)
	config.Cfg.RedisAddr = redisServer.Addr()
	config.Cfg.RedisPrefix = "e1-real-video-test"
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0
	redisManager := platformredis.NewManager()
	t.Cleanup(func() { _ = redisManager.Close() })

	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	videos := newCanvasVideoAnalyses(store, storageapp.MediaClient{Pool: env.pool}, env.storage)
	t.Cleanup(videos.Close)
	projects := testProjectsForEnv(env)
	storageHTTP := bindStorageHTTP(env.storage)
	endpoints := bindCanvasHTTP(store, env.storage, env.generation, projects, videos, storageHTTP, redisManager)

	videoPath := bootstrapTestsrcVideo(t, ffmpeg, 6, 10)
	raw, err := os.ReadFile(videoPath)
	if err != nil {
		t.Fatal(err)
	}
	ownerCtx := canvasTestContext("real-video-owner")
	otherCtx := canvasTestContext("real-video-other")
	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)

	rec := httptest.NewRecorder()
	endpoints.StartCanvasVideoAnalysis(rec, bootstrapVideoFileRequest(t, ownerCtx, string(raw)))
	if rec.Code != http.StatusOK {
		t.Fatalf("real ffmpeg create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var session canvas.CanvasVideoAnalysis
	envelope := decodeBootstrapVideoEnvelope(t, rec)
	if envelope.Code != 0 || json.Unmarshal(envelope.Data, &session) != nil || session.ID == "" || session.DurationMs != 6000 {
		t.Fatalf("real ffmpeg create envelope=%+v session=%+v", envelope, session)
	}

	framesURL := "/api/v1/canvas/video-analysis/" + session.ID + "/frames"
	type frameBatch struct {
		Frames []struct {
			TimestampMs int64  `json:"timestampMs"`
			JPEG        string `json:"jpeg"`
			Digest      string `json:"digest"`
		} `json:"frames"`
		NextMs      *int64 `json:"nextMs"`
		LastFrameUs *int64 `json:"lastFrameUs"`
	}
	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":0,"endMs":4000,"detailed":true}`)).WithContext(ownerCtx), session.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("real ffmpeg frames status=%d body=%s", rec.Code, rec.Body.String())
	}
	var first frameBatch
	if err := json.Unmarshal(decodeBootstrapVideoEnvelope(t, rec).Data, &first); err != nil {
		t.Fatal(err)
	}
	if len(first.Frames) != 8 || first.NextMs != nil || first.Frames[0].TimestampMs != 0 || first.Frames[7].TimestampMs != 3500 || first.LastFrameUs == nil || *first.LastFrameUs != 3_500_000 {
		t.Fatalf("real ffmpeg first batch frames=%d next=%v last=%v", len(first.Frames), first.NextMs, first.LastFrameUs)
	}
	jpegBytes, err := base64.StdEncoding.DecodeString(first.Frames[0].JPEG)
	if err != nil || len(jpegBytes) < 4 {
		t.Fatalf("real ffmpeg frame base64 invalid: len=%d err=%v", len(jpegBytes), err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpegBytes)); err != nil {
		t.Fatalf("real ffmpeg frame is not valid jpeg: %v", err)
	}

	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":4000,"endMs":6000}`)).WithContext(ownerCtx), session.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("real ffmpeg second frames status=%d body=%s", rec.Code, rec.Body.String())
	}
	var second frameBatch
	if err := json.Unmarshal(decodeBootstrapVideoEnvelope(t, rec).Data, &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Frames) != 2 || second.Frames[0].TimestampMs != 4000 || second.Frames[1].TimestampMs != 5000 || second.NextMs != nil {
		t.Fatalf("real ffmpeg second batch=%+v", second.Frames)
	}

	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":0,"endMs":1000}`)).WithContext(otherCtx), session.ID)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign session frames status=%d body=%s", rec.Code, rec.Body.String())
	}
	for range 2 {
		rec = httptest.NewRecorder()
		endpoints.CloseCanvasVideoAnalysis(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/canvas/video-analysis/"+session.ID, nil).WithContext(ownerCtx), session.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("real ffmpeg close status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	endpoints.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, framesURL, strings.NewReader(`{"startMs":0,"endMs":1000}`)).WithContext(ownerCtx), session.ID)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("frames after real close status=%d body=%s", rec.Code, rec.Body.String())
	}
	if entries, err := os.ReadDir(tmpRoot); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "canvas-video-analysis-") {
				t.Fatalf("real ffmpeg session temp dir not released: %s", entry.Name())
			}
		}
	}
	// 验证配置的 FFmpeg 路径确实可被 PrepareCanvasVideoFFmpeg 解析（容器内即 /usr/bin/ffmpeg）。
	mediaClient := storageapp.MediaClient{Pool: env.pool}
	if prepared, err := mediaClient.PrepareCanvasVideoFFmpeg(context.Background()); err != nil || prepared != ffmpeg {
		t.Fatalf("PrepareCanvasVideoFFmpeg=%q err=%v want %q", prepared, err, ffmpeg)
	}
}
