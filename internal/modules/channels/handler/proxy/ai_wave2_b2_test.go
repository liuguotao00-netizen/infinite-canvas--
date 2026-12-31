package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/config"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// TestWave2B2_VideoContentUsesAuthoritativeTargetAndPinnedKey 验证 AIVideoContent：
//   - 严格使用 ResolveOwnedVideoTaskTarget 返回的权威 ProviderRequestID、ChannelID、ModelKey 与 ChannelKeyID；
//   - 忽略客户端伪造的 query model 与 X-Model-Channel-ID；
//   - 通过 AcquireChannelRuntime 传入 PinnedKeyID 拉流并在日志写入 ChannelKeyID/ChannelKeyMasked。
func TestWave2B2_VideoContentUsesAuthoritativeTargetAndPinnedKey(t *testing.T) {
	prevAllowed := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevAllowed })

	var gotPath, gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", "4")
		_, _ = w.Write([]byte("MP4!"))
	}))
	defer upstream.Close()

	var gotChannelID, gotPinnedKeyID string
	var logged logsdto.ApiCallLog
	endpoints := Endpoints{
		IsMiniMaxTTSModelName:     func(string) bool { return false },
		TokenDanceRecoveryMessage: func(string) string { return "" },
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u-video", Username: "alice", Role: "user"}, true
		},
		ResolveOwnedVideoTaskTarget: func(userID, id string) (VideoProxyTarget, bool, error) {
			if userID != "u-video" || id != "task-local-id" {
				return VideoProxyTarget{}, false, nil
			}
			return VideoProxyTarget{
				ChannelID:         "ch-auth",
				ChannelKeyID:      "key-pinned-1",
				ModelKey:          "sora-2",
				ProviderRequestID: "prov-vid-999",
			}, true, nil
		},
		AiUseCases: AiUseCases{
			UserCanUseRemoteModelChannel: func(userprincipal.Actor) bool { return true },
			RequireAuthUserChannelAccess: func(_ AuthUser, channelID string) error {
				if channelID != "ch-auth" {
					t.Fatalf("RequireAuthUserChannelAccess got %q, want ch-auth", channelID)
				}
				return nil
			},
			AcquireChannelRuntime: func(_ context.Context, channelID string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				gotChannelID = channelID
				gotPinnedKeyID = opts.PinnedKeyID
				return channelsdto.ChannelRuntime{
					ID:                channelID,
					APIFormat:         "openai",
					BaseURL:           upstream.URL,
					APIKey:            "sk-pinned-video-secret",
					SelectedKeyID:     "key-pinned-1",
					SelectedKeyMasked: "sk-pin...cret",
					Enabled:           true,
				}, true, nil
			},
			ApplyChannelModelOutboundAuth: func(req *http.Request, ch channelsdto.ModelChannel, _ string) error {
				req.Header.Set("Authorization", "Bearer "+ch.APIKey)
				return nil
			},
			HTTPClientForChannel: func(channelsdto.ModelChannel) *http.Client { return upstream.Client() },
			BuildModelChannelURL: func(ch channelsdto.ModelChannel, path string) string { return ch.BaseURL + path },
			LogUpstreamCall:      func(_ context.Context, call logsdto.ApiCallLog) { logged = call },
			WithProviderAnalytics: func(ctx context.Context, _ logssvc.ProviderAnalyticsContext) context.Context {
				return ctx
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/ai/videos/task-local-id/content?model=spoofed-model", nil)
	req.Header.Set("X-Model-Channel-ID", "ch-spoofed")
	rec := httptest.NewRecorder()
	endpoints.AIVideoContent(rec, req, "task-local-id")

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotChannelID != "ch-auth" || gotPinnedKeyID != "key-pinned-1" {
		t.Fatalf("acquire channel=%q pinnedKey=%q, want ch-auth/key-pinned-1", gotChannelID, gotPinnedKeyID)
	}
	if gotPath != "/videos/prov-vid-999/content" || gotAuth != "Bearer sk-pinned-video-secret" {
		t.Fatalf("upstream path=%q auth=%q", gotPath, gotAuth)
	}
	if logged.ChannelKeyID != "key-pinned-1" || logged.ChannelKeyMasked != "sk-pin...cret" {
		t.Fatalf("proxy log missing key metadata: %+v", logged)
	}
}

// TestWave2B2_AITTSVoicesUsesRuntimeKeyAndReportsFailureCircuit 验证 AITTSVoices：
//   - 经 AcquireChannelRuntime 选健康 Key 代理请求；
//   - 上游返回 429 + Retry-After 时上报单 Key 熔断，并在日志记录 ChannelKeyID/ChannelKeyMasked。
func TestWave2B2_AITTSVoicesUsesRuntimeKeyAndReportsFailureCircuit(t *testing.T) {
	prevAllowed := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevAllowed })

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "45")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"too many requests"}}`)
	}))
	defer upstream.Close()

	var reportedKeyID string
	var reportedStatus int
	var reportedRetryAfter time.Duration
	var logged logsdto.ApiCallLog

	endpoints := Endpoints{
		IsMiniMaxTTSModelName:     func(string) bool { return false },
		TokenDanceRecoveryMessage: func(string) string { return "" },
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u-tts", Username: "bob", Role: "user"}, true
		},
		AiUseCases: AiUseCases{
			UserCanUseRemoteModelChannel: func(userprincipal.Actor) bool { return true },
			SelectModelChannelForModel: func(modelName, channelID string) (channelsdto.ModelChannel, error) {
				return channelsdto.ModelChannel{ID: "ch-tts", BaseURL: upstream.URL, APIFormat: "openai", Enabled: true}, nil
			},
			RequireAuthUserChannelAccess: func(AuthUser, string) error { return nil },
			AcquireChannelRuntime: func(_ context.Context, channelID string, _ channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				return channelsdto.ChannelRuntime{
					ID:                channelID,
					BaseURL:           upstream.URL,
					APIKey:            "sk-tts-live-key",
					SelectedKeyID:     "key-tts-2",
					SelectedKeyMasked: "sk-tts...-key",
				}, true, nil
			},
			RecordUpstreamFailureWithKey: func(_ context.Context, _, _, keyID string, status int, _ string, retryAfter time.Duration) {
				reportedKeyID = keyID
				reportedStatus = status
				reportedRetryAfter = retryAfter
			},
			ApplyChannelModelOutboundAuth: func(req *http.Request, ch channelsdto.ModelChannel, _ string) error {
				if ch.APIKey != "sk-tts-live-key" {
					t.Fatalf("expected acquired runtime key, got %q", ch.APIKey)
				}
				return nil
			},
			HTTPClientForChannel: func(channelsdto.ModelChannel) *http.Client { return upstream.Client() },
			BuildModelChannelURL: func(ch channelsdto.ModelChannel, path string) string { return ch.BaseURL + path },
			LogUpstreamCall:      func(_ context.Context, call logsdto.ApiCallLog) { logged = call },
			WithProviderAnalytics: func(ctx context.Context, _ logssvc.ProviderAnalyticsContext) context.Context {
				return ctx
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/ai/tts/voices?model=tts-1", nil)
	rec := httptest.NewRecorder()
	endpoints.AITTSVoices(rec, req)

	if rec.Code == http.StatusOK {
		t.Fatalf("expected error response, got 200")
	}
	if reportedKeyID != "key-tts-2" || reportedStatus != http.StatusTooManyRequests || reportedRetryAfter != 45*time.Second {
		t.Fatalf("reported circuit = key=%q status=%d retryAfter=%v", reportedKeyID, reportedStatus, reportedRetryAfter)
	}
	if logged.ChannelKeyID != "key-tts-2" || !strings.Contains(logged.ChannelKeyMasked, "sk-tts") {
		t.Fatalf("tts proxy log missing key metadata: %+v", logged)
	}
}
