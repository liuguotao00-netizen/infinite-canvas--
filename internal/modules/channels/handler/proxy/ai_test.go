package proxy

import (
	"context"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testProxyChannel(baseURL string) ModelChannel {
	return ModelChannel{ID: "test-channel", Name: "test", BaseURL: baseURL, Timeout: 5}
}

func TestCopyAIResponseFiltersHeadersAndRecomputesLength(t *testing.T) {
	endpoints := proxyTestEndpoints(t)

	previous := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Set-Cookie", "session=evil; Path=/")
		w.Header().Set("X-Upstream-Secret", "should-not-leak")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"voices":[{"id":"v1"}]}`))
	}))
	defer server.Close()

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+"/tts/voices", nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	body := endpoints.copyAIResponse(recorder, request, testProxyChannel(server.URL), apiLogContext{Context: context.Background()}, nil)

	wantBody := `{"ok":true,"voices":[{"id":"v1"}]}`
	if body != wantBody || recorder.Body.String() != wantBody {
		t.Fatalf("body = %q / recorder = %q, want %q", body, recorder.Body.String(), wantBody)
	}
	response := recorder.Result()
	defer response.Body.Close()
	if got, want := response.Header.Get("Content-Length"), strconv.Itoa(len(wantBody)); got != want {
		t.Fatalf("Content-Length = %q, want %s", got, want)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("Set-Cookie must not be forwarded, got %q", got)
	}
	if got := response.Header.Get("X-Upstream-Secret"); got != "" {
		t.Fatalf("arbitrary upstream header must not be forwarded, got %q", got)
	}
	if got := response.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := response.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := response.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
}

func TestCopyAIResponseVideoStreamsWithoutUpstreamContentLength(t *testing.T) {
	endpoints := proxyTestEndpoints(t)

	previous := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", "11")
		w.Header().Set("Set-Cookie", "frame-cookie=evil")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("video-bytes"))
	}))
	defer server.Close()

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+"/videos/v1/content", nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	body := endpoints.copyAIResponse(recorder, request, testProxyChannel(server.URL), apiLogContext{Context: context.Background()}, nil)
	if body != "" || recorder.Body.String() != "video-bytes" {
		t.Fatalf("body = %q / recorder = %q", body, recorder.Body.String())
	}
	response := recorder.Result()
	defer response.Body.Close()
	if got := response.Header.Get("Content-Length"); got != "" {
		t.Fatalf("video stream Content-Length = %q, want empty", got)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("Set-Cookie must not be forwarded, got %q", got)
	}
	if got := response.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
}

func TestCopyAIResponseBodyRejectsOversize(t *testing.T) {
	recorder := httptest.NewRecorder()
	_, err := copyAIResponseBody(recorder, strings.NewReader("123456789"), false, 8)
	if err == nil {
		t.Fatal("copyAIResponseBody() should reject body exceeding limit")
	}
	if recorder.Body.Len() > 8 {
		t.Fatalf("written bytes = %d, want <= 8", recorder.Body.Len())
	}
}

func proxyTestEndpoints(t *testing.T) Endpoints {
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	return Endpoints{AiUseCases: AiUseCases{HTTPClientForChannel: func(channel ModelChannel) *http.Client {
		return pool.OutboundHTTPClient(time.Duration(channel.Timeout) * time.Second)
	}, IsGeminiChannel: func(ModelChannel) bool { return false }, WithProviderAnalytics: func(ctx context.Context, _ logssvc.ProviderAnalyticsContext) context.Context { return ctx }, LogUpstreamCall: func(context.Context, ApiCallLog) {}}}
}
