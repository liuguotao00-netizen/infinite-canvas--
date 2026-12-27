package canvas

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	canvasmod "mfncanvas/internal/modules/canvas"
	"mfncanvas/internal/platform/kernel"
)

type canvasVideoTestEnvelope struct {
	Code      int             `json:"code"`
	Reason    string          `json:"reason"`
	Data      json.RawMessage `json:"data"`
	Msg       string          `json:"msg"`
	Retryable bool            `json:"retryable"`
}

func newCanvasVideoHandler(t *testing.T, useCases CanvasVideoUseCases) *Handler {
	t.Helper()
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return &Handler{
		Rates: canvasmod.NewRateLimiterWithClient(client, "video-handler-test"),
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "video-owner", Role: "user"}, true
		},
		CanvasVideoUseCases: useCases,
	}
}

func newMultipartVideoRequest(t *testing.T, write func(*multipart.Writer)) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	write(writer)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/canvas/video-analysis", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func multipartFileVideoRequest(t *testing.T, content string, extra func(*multipart.Writer)) *http.Request {
	t.Helper()
	return newMultipartVideoRequest(t, func(writer *multipart.Writer) {
		part, err := writer.CreateFormFile("file", "clip.mp4")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
		if extra != nil {
			extra(writer)
		}
	})
}

func decodeCanvasVideoEnvelope(t *testing.T, rec *httptest.ResponseRecorder) canvasVideoTestEnvelope {
	t.Helper()
	var envelope canvasVideoTestEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode envelope: %v body=%s", err, rec.Body.String())
	}
	return envelope
}

func TestCanvasVideoAnalysisHandlersContract(t *testing.T) {
	var mu sync.Mutex
	var uploaded []byte
	var sourceURL string
	startVerifyCalled := 0
	startCalls := 0
	framesCalls := 0
	closeCalls := 0
	windowSeen := canvasmod.CanvasVideoFrameWindow{}
	closedIDs := []string{}

	var endpoints *Handler
	endpoints = newCanvasVideoHandler(t, CanvasVideoUseCases{
		Start: func(ctx context.Context, owner string, upload io.Reader, videoURL string, verifyUploadEnd func() error) (canvasmod.CanvasVideoAnalysis, error) {
			mu.Lock()
			startCalls++
			mu.Unlock()
			if upload != nil {
				data, err := io.ReadAll(upload)
				if err != nil {
					return canvasmod.CanvasVideoAnalysis{}, err
				}
				mu.Lock()
				uploaded = data
				mu.Unlock()
			}
			mu.Lock()
			sourceURL = videoURL
			mu.Unlock()
			if verifyUploadEnd != nil {
				if err := verifyUploadEnd(); err != nil {
					return canvasmod.CanvasVideoAnalysis{}, err
				}
				mu.Lock()
				startVerifyCalled++
				mu.Unlock()
			}
			return canvasmod.CanvasVideoAnalysis{ID: "session-1", DurationMs: 5005}, nil
		},
		Frames: func(ctx context.Context, owner, id string, window canvasmod.CanvasVideoFrameWindow) (canvasmod.CanvasVideoAnalysisBatch, error) {
			mu.Lock()
			framesCalls++
			windowSeen = window
			mu.Unlock()
			next := int64(2400)
			last := int64(1_000_000)
			return canvasmod.CanvasVideoAnalysisBatch{
				Frames: []canvasmod.CanvasVideoAnalysisFrame{{
					TimestampMs: 1000, JPEG: []byte{0xFF, 0xD8, 0xFF, 0xD9}, Digest: "digest-1",
				}},
				NextMs: &next, LastFrameUs: &last,
			}, nil
		},
		Close: func(owner, id string) {
			mu.Lock()
			closeCalls++
			closedIDs = append(closedIDs, owner+":"+id)
			mu.Unlock()
		},
	})

	// 1) multipart 文件创建会话。
	rec := httptest.NewRecorder()
	endpoints.StartCanvasVideoAnalysis(rec, multipartFileVideoRequest(t, "video-bytes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("file start status=%d body=%s", rec.Code, rec.Body.String())
	}
	envelope := decodeCanvasVideoEnvelope(t, rec)
	if envelope.Code != 0 || envelope.Msg != "ok" {
		t.Fatalf("file start envelope=%+v", envelope)
	}
	var session canvasmod.CanvasVideoAnalysis
	if err := json.Unmarshal(envelope.Data, &session); err != nil || session.ID != "session-1" || session.DurationMs != 5005 {
		t.Fatalf("file start data=%s err=%v", envelope.Data, err)
	}
	if string(uploaded) != "video-bytes" || startVerifyCalled != 1 {
		t.Fatalf("uploaded=%q verify=%d", uploaded, startVerifyCalled)
	}

	// 2) multipart URL 创建会话。
	rec = httptest.NewRecorder()
	endpoints.StartCanvasVideoAnalysis(rec, newMultipartVideoRequest(t, func(writer *multipart.Writer) {
		if err := writer.WriteField("url", "https://example.com/clip.mp4"); err != nil {
			t.Fatal(err)
		}
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("url start status=%d body=%s", rec.Code, rec.Body.String())
	}
	if sourceURL != "https://example.com/clip.mp4" {
		t.Fatalf("sourceURL=%q", sourceURL)
	}

	// 3) 分段取帧透传区间与游标字段，JPEG 以 base64 输出。
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/canvas/video-analysis/session-1/frames",
		strings.NewReader(`{"startMs":0,"endMs":4000,"original":false,"detailed":true,"previousFrameUs":500000}`))
	endpoints.CanvasVideoAnalysisFrames(rec, req, "session-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("frames status=%d body=%s", rec.Code, rec.Body.String())
	}
	if framesCalls != 1 || windowSeen.StartMs != 0 || windowSeen.EndMs != 4000 || !windowSeen.Detailed ||
		windowSeen.Original || windowSeen.PreviousFrameUs == nil || *windowSeen.PreviousFrameUs != 500000 {
		t.Fatalf("frames window=%+v calls=%d", windowSeen, framesCalls)
	}
	var batch struct {
		Frames []struct {
			TimestampMs int64  `json:"timestampMs"`
			JPEG        string `json:"jpeg"`
			Digest      string `json:"digest"`
		} `json:"frames"`
		NextMs      *int64 `json:"nextMs"`
		LastFrameUs *int64 `json:"lastFrameUs"`
	}
	envelope = decodeCanvasVideoEnvelope(t, rec)
	if err := json.Unmarshal(envelope.Data, &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch.Frames) != 1 || batch.Frames[0].TimestampMs != 1000 || batch.Frames[0].Digest != "digest-1" ||
		batch.Frames[0].JPEG != base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 0xFF, 0xD9}) ||
		batch.NextMs == nil || *batch.NextMs != 2400 || batch.LastFrameUs == nil || *batch.LastFrameUs != 1_000_000 {
		t.Fatalf("frames batch=%+v", batch)
	}

	// 4) 关闭会话幂等：重复 DELETE 均返回成功并调用同一用例。
	for range 2 {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodDelete, "/api/v1/canvas/video-analysis/session-1", nil)
		endpoints.CloseCanvasVideoAnalysis(rec, req, "session-1")
		if rec.Code != http.StatusOK {
			t.Fatalf("close status=%d body=%s", rec.Code, rec.Body.String())
		}
		envelope = decodeCanvasVideoEnvelope(t, rec)
		if envelope.Code != 0 || envelope.Msg != "ok" {
			t.Fatalf("close envelope=%+v", envelope)
		}
	}
	if closeCalls != 2 || len(closedIDs) != 2 || closedIDs[0] != "video-owner:session-1" || closedIDs[1] != "video-owner:session-1" {
		t.Fatalf("close calls=%d ids=%v", closeCalls, closedIDs)
	}
	if startCalls != 2 {
		t.Fatalf("start calls=%d", startCalls)
	}
}

func TestCanvasVideoAnalysisHandlerValidation(t *testing.T) {
	useCaseCalls := 0
	useCases := CanvasVideoUseCases{
		Start: func(ctx context.Context, owner string, upload io.Reader, videoURL string, verifyUploadEnd func() error) (canvasmod.CanvasVideoAnalysis, error) {
			useCaseCalls++
			if verifyUploadEnd != nil {
				if err := verifyUploadEnd(); err != nil {
					return canvasmod.CanvasVideoAnalysis{}, err
				}
			}
			return canvasmod.CanvasVideoAnalysis{ID: "s", DurationMs: 1}, nil
		},
		Frames: func(context.Context, string, string, canvasmod.CanvasVideoFrameWindow) (canvasmod.CanvasVideoAnalysisBatch, error) {
			useCaseCalls++
			return canvasmod.CanvasVideoAnalysisBatch{}, nil
		},
		Close: func(string, string) { useCaseCalls++ },
	}
	endpoints := newCanvasVideoHandler(t, useCases)

	// 未认证请求不得进入用例。
	unauthenticated := *endpoints
	unauthenticated.UserFromContext = func(context.Context) (AuthUser, bool) { return AuthUser{}, false }
	rec := httptest.NewRecorder()
	unauthenticated.StartCanvasVideoAnalysis(rec, multipartFileVideoRequest(t, "x", nil))
	if rec.Code != http.StatusUnauthorized || decodeCanvasVideoEnvelope(t, rec).Reason != string(kernel.ReasonUnauthorized) {
		t.Fatalf("unauthenticated start status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	unauthenticated.CanvasVideoAnalysisFrames(rec, httptest.NewRequest(http.MethodPost, "/frames", strings.NewReader(`{}`)), "s")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated frames status=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	unauthenticated.CloseCanvasVideoAnalysis(rec, httptest.NewRequest(http.MethodDelete, "/s", nil), "s")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated close status=%d", rec.Code)
	}
	if useCaseCalls != 0 {
		t.Fatalf("unauthenticated calls=%d", useCaseCalls)
	}

	badStartRequests := []struct {
		name            string
		req             *http.Request
		want            string
		reachesUseCases bool
	}{
		{
			name: "not multipart",
			req:  httptest.NewRequest(http.MethodPost, "/api/v1/canvas/video-analysis", strings.NewReader("not-multipart")),
			want: "请提交一个视频文件或视频 URL",
		},
		{
			name: "missing part",
			req:  newMultipartVideoRequest(t, func(*multipart.Writer) {}),
			want: "缺少视频文件或视频 URL",
		},
		{
			name: "unknown field",
			req: newMultipartVideoRequest(t, func(writer *multipart.Writer) {
				_ = writer.WriteField("other", "x")
			}),
			want: "视频来源字段无效",
		},
		{
			name: "file without filename",
			req: newMultipartVideoRequest(t, func(writer *multipart.Writer) {
				_ = writer.WriteField("file", "bytes")
			}),
			want: "请选择视频文件",
		},
		{
			name: "empty url",
			req: newMultipartVideoRequest(t, func(writer *multipart.Writer) {
				_ = writer.WriteField("url", "")
			}),
			want: "视频 URL 无效",
		},
		{
			name: "oversized url",
			req: newMultipartVideoRequest(t, func(writer *multipart.Writer) {
				_ = writer.WriteField("url", strings.Repeat("a", 8193))
			}),
			want: "视频 URL 无效",
		},
		{
			name: "url with extra part",
			req: newMultipartVideoRequest(t, func(writer *multipart.Writer) {
				_ = writer.WriteField("url", "https://example.com/a.mp4")
				_ = writer.WriteField("extra", "x")
			}),
			want: canvasmod.ErrCanvasVideoSourceForm.Error(),
		},
		{
			name: "file with extra part",
			req: multipartFileVideoRequest(t, "video", func(writer *multipart.Writer) {
				_ = writer.WriteField("extra", "x")
			}),
			want:            canvasmod.ErrCanvasVideoSourceForm.Error(),
			reachesUseCases: true,
		},
	}
	expectedCalls := 0
	for _, tc := range badStartRequests {
		before := useCaseCalls
		rec := httptest.NewRecorder()
		endpoints.StartCanvasVideoAnalysis(rec, tc.req)
		envelope := decodeCanvasVideoEnvelope(t, rec)
		if rec.Code != http.StatusBadRequest || envelope.Reason != string(kernel.ReasonInvalidArgument) || envelope.Msg != tc.want {
			t.Errorf("%s: status=%d envelope=%+v", tc.name, rec.Code, envelope)
		}
		if calls := useCaseCalls - before; (calls == 1) != tc.reachesUseCases {
			t.Errorf("%s: use case calls=%d wantReach=%v", tc.name, calls, tc.reachesUseCases)
		}
		if tc.reachesUseCases {
			expectedCalls++
		}
	}
	if useCaseCalls != expectedCalls {
		t.Fatalf("invalid start requests reached use case: %d", useCaseCalls)
	}

	// 取帧请求体：4096 字节上限、拒绝未知字段、空 ID 拒绝。
	badFrameRequests := []struct {
		name string
		id   string
		body string
	}{
		{name: "empty id", id: "", body: `{"startMs":0,"endMs":1000}`},
		{name: "malformed json", id: "s", body: `{"startMs":`},
		{name: "unknown field", id: "s", body: `{"startMs":0,"endMs":1000,"legacy":true}`},
		{name: "oversized body", id: "s", body: `{"startMs":0,"endMs":1000,"pad":"` + strings.Repeat("x", 4096) + `"}`},
	}
	for _, tc := range badFrameRequests {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/frames", strings.NewReader(tc.body))
		endpoints.CanvasVideoAnalysisFrames(rec, req, tc.id)
		if rec.Code != http.StatusBadRequest || decodeCanvasVideoEnvelope(t, rec).Reason != string(kernel.ReasonInvalidArgument) {
			t.Errorf("%s: status=%d body=%s", tc.name, rec.Code, rec.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	endpoints.CloseCanvasVideoAnalysis(rec, httptest.NewRequest(http.MethodDelete, "/x", nil), "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty close id status=%d", rec.Code)
	}
	if useCaseCalls != expectedCalls {
		t.Fatalf("invalid requests reached use case: %d want=%d", useCaseCalls, expectedCalls)
	}
}

func TestCanvasVideoAnalysisErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		status     int
		reason     kernel.ErrorReason
		msg        string
		retryable  bool
		retryAfter string
	}{
		{name: "source form", err: canvasmod.ErrCanvasVideoSourceForm, status: 400, reason: kernel.ReasonInvalidArgument, msg: canvasmod.ErrCanvasVideoSourceForm.Error()},
		{name: "invalid source", err: canvasmod.ErrCanvasVideoInvalidSource, status: 400, reason: kernel.ReasonInvalidArgument, msg: canvasmod.ErrCanvasVideoInvalidSource.Error()},
		{name: "invalid window", err: canvasmod.ErrCanvasVideoInvalidWindow, status: 400, reason: kernel.ReasonInvalidArgument, msg: canvasmod.ErrCanvasVideoInvalidWindow.Error()},
		{name: "source unavailable", err: canvasmod.ErrCanvasVideoSourceUnavailable, status: 424, reason: kernel.ReasonCanvasVideoSourceUnavailable, msg: canvasmod.ErrCanvasVideoSourceUnavailable.Error()},
		{name: "not found", err: canvasmod.ErrCanvasVideoAnalysisNotFound, status: 404, reason: kernel.ReasonNotFound, msg: canvasmod.ErrCanvasVideoAnalysisNotFound.Error()},
		{name: "busy", err: canvasmod.ErrCanvasVideoAnalysisBusy, status: 429, reason: kernel.ReasonCanvasVideoAnalysisBusy, msg: canvasmod.ErrCanvasVideoAnalysisBusy.Error(), retryable: true, retryAfter: "1"},
		{name: "too large", err: canvasmod.ErrCanvasVideoTooLarge, status: 413, reason: kernel.ReasonCanvasVideoTooLarge, msg: canvasmod.ErrCanvasVideoTooLarge.Error()},
		{name: "max bytes reader", err: &http.MaxBytesError{Limit: 10}, status: 413, reason: kernel.ReasonCanvasVideoTooLarge, msg: canvasmod.ErrCanvasVideoTooLarge.Error()},
		{name: "no decoder", err: canvasmod.ErrCanvasVideoNoDecoder, status: 422, reason: kernel.ReasonCanvasVideoNoDecoder, msg: canvasmod.ErrCanvasVideoNoDecoder.Error()},
		{name: "deadline", err: context.DeadlineExceeded, status: 504, reason: kernel.ReasonTimeout, msg: "视频分析超时"},
		{name: "internal", err: errors.New("ffmpeg path /secret/tmp/file"), status: 422, reason: kernel.ReasonCanvasVideoExtractionFailed, msg: "视频无法读取或取帧失败"},
	}
	for _, tc := range cases {
		endpoints := newCanvasVideoHandler(t, CanvasVideoUseCases{
			Start: func(context.Context, string, io.Reader, string, func() error) (canvasmod.CanvasVideoAnalysis, error) {
				return canvasmod.CanvasVideoAnalysis{}, tc.err
			},
		})
		rec := httptest.NewRecorder()
		endpoints.StartCanvasVideoAnalysis(rec, multipartFileVideoRequest(t, "video", nil))
		envelope := decodeCanvasVideoEnvelope(t, rec)
		if rec.Code != tc.status || envelope.Code != 1 || envelope.Reason != string(tc.reason) ||
			envelope.Msg != tc.msg || envelope.Retryable != tc.retryable {
			t.Errorf("%s: status=%d envelope=%+v", tc.name, rec.Code, envelope)
		}
		if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "errorCode") {
			t.Errorf("%s: response leaked internal details: %s", tc.name, rec.Body.String())
		}
		if tc.retryAfter != "" && rec.Header().Get("Retry-After") != tc.retryAfter {
			t.Errorf("%s: Retry-After=%q", tc.name, rec.Header().Get("Retry-After"))
		}
	}

	// 内核错误原样透传。
	endpoints := newCanvasVideoHandler(t, CanvasVideoUseCases{
		Frames: func(context.Context, string, string, canvasmod.CanvasVideoFrameWindow) (canvasmod.CanvasVideoAnalysisBatch, error) {
			return canvasmod.CanvasVideoAnalysisBatch{}, kernel.NotFound("不存在")
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/frames", strings.NewReader(`{"startMs":0,"endMs":1000}`))
	endpoints.CanvasVideoAnalysisFrames(rec, req, "s")
	envelope := decodeCanvasVideoEnvelope(t, rec)
	if rec.Code != http.StatusNotFound || envelope.Reason != string(kernel.ReasonNotFound) || envelope.Msg != "不存在" {
		t.Fatalf("kernel passthrough status=%d envelope=%+v", rec.Code, envelope)
	}
}

func TestCanvasVideoAnalysisStartRateLimitAndUnavailableRedis(t *testing.T) {
	startCalls := 0
	endpoints := newCanvasVideoHandler(t, CanvasVideoUseCases{
		Start: func(context.Context, string, io.Reader, string, func() error) (canvasmod.CanvasVideoAnalysis, error) {
			startCalls++
			return canvasmod.CanvasVideoAnalysis{ID: "s", DurationMs: 1}, nil
		},
	})
	for i := 0; i < canvasTaskRateLimit; i++ {
		rec := httptest.NewRecorder()
		endpoints.StartCanvasVideoAnalysis(rec, multipartFileVideoRequest(t, "video", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d status=%d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	endpoints.StartCanvasVideoAnalysis(rec, multipartFileVideoRequest(t, "video", nil))
	envelope := decodeCanvasVideoEnvelope(t, rec)
	if rec.Code != http.StatusTooManyRequests || envelope.Reason != string(kernel.ReasonRateLimited) ||
		!envelope.Retryable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limited status=%d envelope=%+v retryAfter=%q", rec.Code, envelope, rec.Header().Get("Retry-After"))
	}
	if startCalls != canvasTaskRateLimit {
		t.Fatalf("rate limited request reached use case: calls=%d", startCalls)
	}

	unavailable := *endpoints
	unavailable.Rates = canvasmod.NewRateLimiterWithClient(nil, "video-handler-test")
	rec = httptest.NewRecorder()
	unavailable.StartCanvasVideoAnalysis(rec, multipartFileVideoRequest(t, "video", nil))
	envelope = decodeCanvasVideoEnvelope(t, rec)
	if rec.Code != http.StatusServiceUnavailable || envelope.Reason != string(kernel.ReasonUnavailable) {
		t.Fatalf("unavailable redis status=%d envelope=%+v", rec.Code, envelope)
	}
}
