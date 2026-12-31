package application

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/outbound"
)

// TestDirectVoiceDesignMultiKeyFailover 验证音色设计遇 401/403 明确拒绝时自动上报故障 Key 并切下一把健康 Key 重试（最多 3 把）。
func TestDirectVoiceDesignMultiKeyFailover(t *testing.T) {
	setTestPrivateUpstreams(t)
	store := openTestStore(t)

	var (
		mu             sync.Mutex
		seenAuth       []string
		reportedKeyIDs []string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/voice_design" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		auth := r.Header.Get("Authorization")
		mu.Lock()
		seenAuth = append(seenAuth, auth)
		mu.Unlock()
		switch auth {
		case "Bearer sk-voice-1":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"base_resp":{"status_code":1004,"status_msg":"invalid api key"}}`))
		case "Bearer sk-voice-2":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"base_resp":{"status_code":1004,"status_msg":"forbidden key"}}`))
		case "Bearer sk-voice-3":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"voice_id":"vd-ok-3","trial_audio":"aabb","base_resp":{"status_code":0,"status_msg":"success"}}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer upstream.Close()

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)

	keyPool := []struct {
		id     string
		secret string
	}{
		{"vk-1", "sk-voice-1"},
		{"vk-2", "sk-voice-2"},
		{"vk-3", "sk-voice-3"},
	}

	svc := New(store, Deps{
		Identity: IdentityDeps{
			UserActive: func(*gorm.DB, string) (bool, error) { return true, nil },
		},
		Settings: SettingsDeps{
			FeatureEnabled: func(*gorm.DB, string) (bool, error) { return false, nil },
		},
		Channels: ChannelDeps{
			AcquireModelChannel: func(_ context.Context, _ *gorm.DB, id string, opts channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				excluded := map[string]bool{}
				for _, k := range opts.ExcludeKeyIDs {
					excluded[k] = true
				}
				for _, item := range keyPool {
					if excluded[item.id] {
						continue
					}
					return channelsdto.ChannelRuntime{
						ID:                id,
						Name:              "minimax-pool",
						BaseURL:           upstream.URL,
						APIKey:            item.secret,
						SelectedKeyID:     item.id,
						SelectedKeyMasked: "sk-voi...",
						Enabled:           true,
					}, true, nil
				}
				return channelsdto.ChannelRuntime{}, false, nil
			},
			RecordRouteUpstreamFailureWithKey: func(_ context.Context, _, _, keyID string, _ int, _ string, _ time.Duration) {
				mu.Lock()
				reportedKeyIDs = append(reportedKeyIDs, keyID)
				mu.Unlock()
			},
		},
		Logs: LogDeps{
			LogUpstreamCall: func(context.Context, generationdto.TaskLogEntry) {},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})

	res, err := svc.ExecuteDirectVoiceDesign(context.Background(), Actor{ID: "u-voice-1", Role: "user"}, generationdto.DirectVoiceDesignRequest{
		Model:     "speech-2.5-hd",
		ChannelID: "ch-minimax",
		Prompt:    "温暖沉稳的男声播音腔",
	})
	if err != nil {
		t.Fatalf("ExecuteDirectVoiceDesign failed: %v", err)
	}
	if res == nil || !strings.Contains(string(res.RawPayload), "vd-ok-3") {
		t.Fatalf("unexpected voice design result: %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seenAuth) != 3 || seenAuth[0] != "Bearer sk-voice-1" || seenAuth[1] != "Bearer sk-voice-2" || seenAuth[2] != "Bearer sk-voice-3" {
		t.Fatalf("seenAuth = %v, want 3 sequential key attempts", seenAuth)
	}
	if len(reportedKeyIDs) != 2 || reportedKeyIDs[0] != "vk-1" || reportedKeyIDs[1] != "vk-2" {
		t.Fatalf("reportedKeyIDs = %v, want [vk-1 vk-2]", reportedKeyIDs)
	}
}

// TestDirectVoiceCloneMultiKeyFailoverReuploadsSampleAudio 验证音色克隆使用 SampleResourceKey 时：
// Key1 上传音频拿到 file_id=1001 后 /v1/voice_clone 返回 401，自动切换 Key2 并用 Key2 重新上传音频拿到 file_id=2002 再完成复刻。
func TestDirectVoiceCloneMultiKeyFailoverReuploadsSampleAudio(t *testing.T) {
	setTestPrivateUpstreams(t)
	store := openTestStore(t)

	var (
		mu             sync.Mutex
		uploadAuths    []string
		cloneRequests  []struct{ auth, fileID string }
		reportedKeyIDs []string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/files/upload":
			mu.Lock()
			uploadAuths = append(uploadAuths, auth)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if auth == "Bearer sk-clone-1" {
				_, _ = w.Write([]byte(`{"file":{"file_id":1001},"base_resp":{"status_code":0,"status_msg":"ok"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"file":{"file_id":2002},"base_resp":{"status_code":0,"status_msg":"ok"}}`))
		case "/v1/voice_clone":
			bodyBytes, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(bodyBytes, &payload)
			fileIDStr := strings.TrimSpace(stringValueAny(payload["file_id"]))
			mu.Lock()
			cloneRequests = append(cloneRequests, struct{ auth, fileID string }{auth: auth, fileID: fileIDStr})
			mu.Unlock()
			if auth == "Bearer sk-clone-1" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"base_resp":{"status_code":1004,"status_msg":"unauthorized"}}`))
				return
			}
			if fileIDStr != "2002" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"base_resp":{"status_code":2013,"status_msg":"file_id does not belong to current key"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"voice_id":"vc-ok-2","base_resp":{"status_code":0,"status_msg":"success"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)

	keyPool := []struct {
		id     string
		secret string
	}{
		{"ck-1", "sk-clone-1"},
		{"ck-2", "sk-clone-2"},
	}

	svc := New(store, Deps{
		Identity: IdentityDeps{
			UserActive: func(*gorm.DB, string) (bool, error) { return true, nil },
		},
		Settings: SettingsDeps{
			FeatureEnabled: func(*gorm.DB, string) (bool, error) { return false, nil },
		},
		Media: MediaDeps{
			LoadGenerationMedia: func(ownerID, resourceID string) (generationsvc.GenerationMediaObject, error) {
				return generationsvc.GenerationMediaObject{
					ID:       resourceID,
					OwnerID:  ownerID,
					MimeType: "audio/mpeg",
					Size:     12,
					Ready:    true,
				}, nil
			},
			OpenGenerationMedia: func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader([]byte("ID3-mock-mp3"))), nil
			},
		},
		Channels: ChannelDeps{
			AcquireModelChannel: func(_ context.Context, _ *gorm.DB, id string, opts channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				excluded := map[string]bool{}
				for _, k := range opts.ExcludeKeyIDs {
					excluded[k] = true
				}
				for _, item := range keyPool {
					if excluded[item.id] {
						continue
					}
					return channelsdto.ChannelRuntime{
						ID:                id,
						Name:              "minimax-clone",
						BaseURL:           upstream.URL,
						APIKey:            item.secret,
						SelectedKeyID:     item.id,
						SelectedKeyMasked: "sk-clo...",
						Enabled:           true,
					}, true, nil
				}
				return channelsdto.ChannelRuntime{}, false, nil
			},
			RecordRouteUpstreamFailureWithKey: func(_ context.Context, _, _, keyID string, _ int, _ string, _ time.Duration) {
				mu.Lock()
				reportedKeyIDs = append(reportedKeyIDs, keyID)
				mu.Unlock()
			},
		},
		Logs: LogDeps{
			LogUpstreamCall: func(context.Context, generationdto.TaskLogEntry) {},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})

	res, err := svc.ExecuteDirectVoiceClone(context.Background(), Actor{ID: "u-clone-1", Role: "user"}, generationdto.DirectVoiceCloneRequest{
		Model:             "speech-2.5-hd",
		ChannelID:         "ch-minimax",
		SampleResourceKey: "resource:res-sample-audio-1",
	})
	if err != nil {
		t.Fatalf("ExecuteDirectVoiceClone failed: %v", err)
	}
	if res == nil || !strings.Contains(string(res.RawPayload), "vc-ok-2") {
		t.Fatalf("unexpected voice clone result: %+v", res)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(uploadAuths) != 2 || uploadAuths[0] != "Bearer sk-clone-1" || uploadAuths[1] != "Bearer sk-clone-2" {
		t.Fatalf("uploadAuths = %v, want reupload with sk-clone-2 after failover", uploadAuths)
	}
	if len(cloneRequests) != 2 || cloneRequests[0].fileID != "1001" || cloneRequests[1].fileID != "2002" {
		t.Fatalf("cloneRequests = %+v, want [1001, 2002]", cloneRequests)
	}
	if len(reportedKeyIDs) != 1 || reportedKeyIDs[0] != "ck-1" {
		t.Fatalf("reportedKeyIDs = %v, want [ck-1]", reportedKeyIDs)
	}
}
