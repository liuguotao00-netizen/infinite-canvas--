package application

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	channelsservice "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/kernel"
)

func TestResolveAuthoritativeReferenceVideosOverridesClientDurationAndEnforcesBilling(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	seedVideo := func(id, userID string, durationMs int64, width, height int) {
		t.Helper()
		res := &storagedto.Resource{
			ID: id, UserID: userID, Kind: "video", Status: storagedto.ResourceStatusReady,
			Provider: "s3", ObjectKey: "vid/" + id + ".mp4", MimeType: "video/mp4",
			Size: 1024, Width: width, Height: height, DurationMs: durationMs,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := storagerepository.NewStore(store).CreateResource(res); err != nil {
			t.Fatalf("create video resource %s: %v", id, err)
		}
	}
	seedVideo("vid-auth-1", "user-1", 12500, 1280, 720)
	seedVideo("vid-no-dur", "user-1", 0, 1280, 720)
	seedVideo("vid-other", "user-2", 8000, 1280, 720)

	// 1. 客户端伪造 durationMs=1000，必须被服务端权威 12500ms 覆写。
	input := map[string]any{
		"referenceVideos": []any{
			map[string]any{"storageKey": "resource:vid-auth-1", "durationMs": 1000, "duration_ms": 1000},
		},
	}
	if err := resolveAuthoritativeReferenceVideos(store, "user-1", input, true); err != nil {
		t.Fatalf("resolve authoritative video failed: %v", err)
	}
	item := input["referenceVideos"].([]any)[0].(map[string]any)
	if item["durationMs"] != int64(12500) {
		t.Fatalf("durationMs = %#v, want 12500", item["durationMs"])
	}
	if _, exists := item["duration_ms"]; exists {
		t.Fatalf("legacy duration_ms must be stripped: %#v", item)
	}

	// 2. refBillingEnabled=true 且资源无权威时长时，必须清除伪造值并返回 400。
	noDurInput := map[string]any{
		"referenceVideos": []any{
			map[string]any{"storageKey": "resource:vid-no-dur", "durationMs": 5000},
		},
	}
	err := resolveAuthoritativeReferenceVideos(store, "user-1", noDurInput, true)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("missing authoritative duration want 400, got %v", err)
	}
	if _, exists := noDurInput["referenceVideos"].([]any)[0].(map[string]any)["durationMs"]; exists {
		t.Fatalf("client fake durationMs must be cleared when server duration <= 0")
	}

	// 3. refBillingEnabled=true 且存在裸外链（无 storageKey）时，必须返回 400 拒单。
	externalInput := map[string]any{
		"referenceVideos": []any{
			map[string]any{"url": "https://cdn.example.com/fake.mp4", "durationMs": 2000},
		},
	}
	err = resolveAuthoritativeReferenceVideos(store, "user-1", externalInput, true)
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("external link under refBillingEnabled want 400, got %v", err)
	}

	// 4. 跨用户引用他人视频资源必须拒绝。
	crossInput := map[string]any{
		"referenceVideos": []any{
			map[string]any{"storageKey": "resource:vid-other", "durationMs": 2000},
		},
	}
	if err := resolveAuthoritativeReferenceVideos(store, "user-1", crossInput, false); err == nil {
		t.Fatal("cross-user video resource must be rejected")
	}

	// 5. 视频处理任务强制按服务端权威时长重算 videoSeconds。
	svc := testService(t, store)
	procInput := map[string]any{
		"config": map[string]any{"interfaceType": "video-enhance"},
		"referenceVideos": []any{
			map[string]any{"storageKey": "resource:vid-auth-1", "durationMs": 1000, "width": 1280, "height": 720},
		},
	}
	profile := &channelsservice.ModelCapabilityConfig{
		Video: &channelsservice.VideoCapabilityConfig{
			DefaultOperation: channelsservice.VideoProcessingOperationEnhance,
			Processing:       &channelsservice.VideoProcessingConfig{FPSPolicy: channelsservice.VideoProcessingFPSKeepSource, MaxSourceSeconds: 180},
		},
	}
	if err := svc.enforceVideoProcessingSourceAuthority(store, "user-1", procInput, profile); err != nil {
		t.Fatalf("enforceVideoProcessingSourceAuthority failed: %v", err)
	}
	if cfg := procInput["config"].(map[string]any); cfg["videoSeconds"] != "13" {
		t.Fatalf("videoSeconds = %#v, want 13 (ceil(12500ms))", cfg["videoSeconds"])
	}
}

func TestHydrateVideoProcessingPreservesAuthoritativeDurationAndRejectsMissing(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	// 客户端同时传了 data: URL 与伪造 DurationMs=1000，水合阶段必须保留服务端权威 DurationMs=15000。
	ops := testGenerationMediaOps(t, func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
		if resourceID == "vid-ok" {
			return generationsvc.GenerationMediaObject{
				ID: "vid-ok", OwnerID: userID, MimeType: "video/mp4", Size: 2048,
				Width: 1280, Height: 720, DurationMs: 15000, Ready: true,
			}, nil
		}
		return generationsvc.GenerationMediaObject{
			ID: "vid-zero", OwnerID: userID, MimeType: "video/mp4", Size: 2048,
			Width: 1280, Height: 720, DurationMs: 0, Ready: true,
		}, nil
	}, func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
		return nil, errors.New("should not open stream")
	}, nil)

	procInput := channelsservice.Input{
		Mode: "video",
		Config: channelsservice.Config{
			CapabilityConfig: &channelsservice.ModelCapabilityConfig{
				Video: &channelsservice.VideoCapabilityConfig{
					Processing: &channelsservice.VideoProcessingConfig{FPSPolicy: channelsservice.VideoProcessingFPSKeepSource},
				},
			},
		},
		ReferenceVideos: []channelsservice.Media{{
			StorageKey: "resource:vid-ok",
			DataURL:    "data:video/mp4;base64,AAAA",
			DurationMs: 1000,
		}},
	}
	if err := svc.hydrateGenerationMediaWithOps(context.Background(), store, "user-1", &procInput, generationsvc.ProviderMediaHydrationPolicy{}, ops); err != nil {
		t.Fatalf("hydrate valid video processing failed: %v", err)
	}
	if procInput.ReferenceVideos[0].DurationMs != 15000 {
		t.Fatalf("hydrated DurationMs = %d, want 15000", procInput.ReferenceVideos[0].DurationMs)
	}

	// 服务端 DurationMs=0 的视频处理源视频必须在水合阶段被拒绝。
	zeroInput := procInput
	zeroInput.ReferenceVideos = []channelsservice.Media{{
		StorageKey: "resource:vid-zero",
		DataURL:    "data:video/mp4;base64,AAAA",
		DurationMs: 5000,
	}}
	if err := svc.hydrateGenerationMediaWithOps(context.Background(), store, "user-1", &zeroInput, generationsvc.ProviderMediaHydrationPolicy{}, ops); err == nil {
		t.Fatal("video processing with server DurationMs=0 must be rejected during hydration")
	}
}
