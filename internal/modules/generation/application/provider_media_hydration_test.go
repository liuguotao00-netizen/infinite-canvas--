package application

import (
	generationsvc "mfncanvas/internal/modules/generation/service"

	gorm "gorm.io/gorm"

	"bytes"
	"context"
	"errors"
	"io"
	channelsservice "mfncanvas/internal/modules/channels/service"

	storagedto "mfncanvas/internal/modules/storage/dto"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/config"
	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"testing"
	"time"
)

func TestHydrateStorageKeyPreferURLUsesSignedURL(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	seedCloudResource(store, t, "obj-1")
	ops := testGenerationMediaOps(t, func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
		if userID != "user-1" || resourceID != "obj-1" {
			t.Fatalf("lookup user=%s resource=%s", userID, resourceID)
		}
		return generationsvc.GenerationMediaObject{
			ID: "obj-1", OwnerID: userID, MimeType: "image/png", Size: 8,
			Width: 32, Height: 32, Ready: true, ObjectStorage: true,
		}, nil
	}, func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
		return nil, errors.New("prefer-url 不应读取字节")
	}, nil)

	input := channelsservice.Input{
		Mode:            "image",
		ReferenceImages: []channelsservice.Media{{StorageKey: "resource:obj-1"}},
	}
	if err := svc.hydrateGenerationMediaWithOps(context.Background(), store, "user-1", &input, generationsvc.ProviderMediaHydrationPolicy{PreferURL: true}, ops); err != nil {
		t.Fatal(err)
	}
	got := input.ReferenceImages[0]
	if !strings.Contains(got.URL, "media.s3.us-east-1.amazonaws.com/path/obj-1.png?") || !strings.Contains(got.URL, "X-Amz-Signature=") ||
		got.DataURL != "" || got.MimeType != "image/png" || got.Bytes != 8 {
		t.Fatalf("hydrated media = %#v", got)
	}
}

func TestHydrateMaskForcesBytes(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	ops := testGenerationMediaOps(t, func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
		return generationsvc.GenerationMediaObject{
			ID: resourceID, OwnerID: userID, MimeType: "image/png", Size: 3,
			Ready: true, ObjectStorage: true,
		}, nil
	}, func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader([]byte("png"))), nil
	}, func() int64 { return 1 << 20 })

	input := channelsservice.Input{
		Mode: "image",
		Mask: &channelsservice.Media{StorageKey: "resource:mask", URL: "https://cdn.example.com/stale.png"},
	}
	if err := svc.hydrateGenerationMediaWithOps(context.Background(), store, "user-1", &input, generationsvc.ProviderMediaHydrationPolicy{PreferURL: true}, ops); err != nil {
		t.Fatal(err)
	}
	if input.Mask.URL != "" || !strings.HasPrefix(input.Mask.DataURL, "data:image/png;base64,") {
		t.Fatalf("mask = %#v", input.Mask)
	}
}

func TestHydrateTextMessageMediaInlinesResourceAndKeepsTextNote(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)
	ops := testGenerationMediaOps(t, func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
		if resourceID != "img-1" {
			t.Fatalf("resource = %s", resourceID)
		}
		return generationsvc.GenerationMediaObject{
			ID: resourceID, OwnerID: userID, MimeType: "image/png", Size: 3,
			Ready: true, ObjectStorage: true,
		}, nil
	}, func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader([]byte("png"))), nil
	}, func() int64 { return 1 << 20 })

	input := channelsservice.Input{
		Mode: "text",
		Messages: []channelsservice.TextMessage{{
			Role: "user",
			Content: []any{
				map[string]any{"type": "text", "text": "参考提示\n[参考视频] demo.mp4"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "", "storageKey": "resource:img-1"}},
			},
		}},
	}
	if err := svc.hydrateGenerationMediaWithOps(context.Background(), store, "user-1", &input, generationsvc.ProviderMediaHydrationPolicy{PreferURL: true}, ops); err != nil {
		t.Fatal(err)
	}
	parts := input.Messages[0].Content.([]any)
	if parts[0].(map[string]any)["text"] != "参考提示\n[参考视频] demo.mp4" {
		t.Fatalf("text part = %#v", parts[0])
	}
	image := parts[1].(map[string]any)["image_url"].(map[string]any)
	if !strings.HasPrefix(image["url"].(string), "data:image/png;base64,") || image["storageKey"] != nil {
		t.Fatalf("image part = %#v", image)
	}
}

func TestHydrateTextMessageMediaHonorsExplicitURLTransport(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)
	seedCloudResource(store, t, "obj-msg")
	ops := testGenerationMediaOps(t, func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
		return generationsvc.GenerationMediaObject{
			ID: resourceID, OwnerID: userID, MimeType: "image/png", Size: 8,
			Ready: true, ObjectStorage: true,
		}, nil
	}, func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
		return nil, errors.New("explicit url 不应读取字节")
	}, nil)

	input := channelsservice.Input{
		Mode:   "text",
		Config: channelsservice.Config{ResolvedMediaTransport: channelsservice.ReferenceMediaTransport{Image: "url"}},
		Messages: []channelsservice.TextMessage{{
			Role: "user",
			Content: []any{
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "", "storageKey": "resource:obj-msg"}},
			},
		}},
	}
	if err := svc.hydrateGenerationMediaWithOps(context.Background(), store, "user-1", &input, generationsvc.ProviderMediaHydrationPolicy{}, ops); err != nil {
		t.Fatal(err)
	}
	image := input.Messages[0].Content.([]any)[0].(map[string]any)["image_url"].(map[string]any)
	url, _ := image["url"].(string)
	if !strings.Contains(url, "X-Amz-Signature=") || image["storageKey"] != nil {
		t.Fatalf("image part = %#v", image)
	}
}

func TestHydrateTextMessageMediaRejectsUnsupportedImageWhenModelHasNoVision(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)
	ops := testGenerationMediaOps(t, nil, nil, nil)
	input := channelsservice.Input{
		Mode: "text",
		Config: channelsservice.Config{CapabilityConfig: &channelsservice.ModelCapabilityConfig{
			Text: &channelsservice.TextCapabilityConfig{References: channelsservice.TextReferenceConfig{MaxImages: 0}},
		}},
		Messages: []channelsservice.TextMessage{{
			Role:    "user",
			Content: []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "", "storageKey": "resource:img-1"}}},
		}},
	}
	if err := svc.hydrateGenerationMediaWithOps(context.Background(), store, "user-1", &input, generationsvc.ProviderMediaHydrationPolicy{}, ops); err == nil {
		t.Fatal("模型不支持参考图片时必须显式拒绝，不能静默丢图")
	}
}

func testGenerationMediaOps(t *testing.T, load func(string, string) (generationsvc.GenerationMediaObject, error), open func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error), limit func() int64) generationsvc.GenerationMediaOps {
	t.Helper()
	return generationsvc.GenerationMediaOps{Load: load, Open: open, ByteLimit: func() (int64, error) {
		if limit == nil {
			return 0, nil
		}
		return limit(), nil
	}}
}

// seedCloudResource 写入真实的 S3 存储位置快照与资源行，验证媒体地址只从数据库真相源解析。
func seedCloudResource(store *gorm.DB, t *testing.T, resourceID string) storagedto.Resource {
	t.Helper()
	prevKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "provider-media-url-test-key"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prevKey })

	provider := storagesvc.NormalizeStorageProvider(storagedto.StorageProvider{
		Type: storagedto.StorageProviderTypeS3, Vendor: storagedto.StorageVendorS3,
		Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", Enabled: true,
	})
	if err := storagesvc.SyncPlatformStorageLocationsTx(store, storagedto.PrivateStorageSetting{
		Providers: []storagedto.StorageProvider{provider},
	}); err != nil {
		t.Fatalf("sync location: %v", err)
	}
	var location struct{ ID string }
	if err := store.Table("storage_locations").Select("id").Where("scope = ? AND owner_id = ?", "platform", "").Take(&location).Error; err != nil {
		t.Fatalf("load location: %v", err)
	}
	now := time.Now().UTC()
	resource := &storagedto.Resource{
		ID: resourceID, UserID: "user-1", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: storagedto.StorageVendorS3, ObjectKey: "path/" + resourceID + ".png",
		MimeType: "image/png", Size: 8, StorageSettingID: location.ID,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := storagerepository.NewStore(store).CreateResource(resource); err != nil {
		t.Fatalf("create resource: %v", err)
	}
	t.Cleanup(func() { _ = storagerepository.NewStore(store).DeleteResourceRow(resourceID) })
	return *resource
}

func TestContentMediaPartsAndTypedSliceHydration(t *testing.T) {
	typedParts := []map[string]any{
		{"type": "text", "text": "describe image"},
		{"type": "image_url", "image_url": map[string]any{"url": "resource:img-1"}},
	}
	parts, ok := contentMediaParts(typedParts)
	if !ok || len(parts) != 2 {
		t.Fatalf("contentMediaParts([]map[string]any) = (%v, %v), want len=2", parts, ok)
	}
	input := channelsservice.Input{
		Mode: "text",
		Messages: []channelsservice.TextMessage{
			{Role: "user", Content: typedParts},
		},
	}
	if !directTextInputHasMedia(input) {
		t.Fatal("directTextInputHasMedia must detect []map[string]any media parts")
	}

	clonedRaw := shallowCloneMediaPartsIfNeeded(typedParts)
	clonedParts, ok := clonedRaw.([]any)
	if !ok || len(clonedParts) != 2 {
		t.Fatalf("shallowCloneMediaPartsIfNeeded returned %T, want []any len=2", clonedRaw)
	}
	clonedImg := clonedParts[1].(map[string]any)["image_url"].(map[string]any)
	clonedImg["url"] = "https://mutated.example/img.png"
	if got := typedParts[1]["image_url"].(map[string]any)["url"]; got != "resource:img-1" {
		t.Fatalf("shallowCloneMediaPartsIfNeeded mutated caller map: got %v", got)
	}

	svc := New(nil, Deps{})
	ops := generationsvc.GenerationMediaOps{
		Load: func(_, resourceID string) (generationsvc.GenerationMediaObject, error) {
			return generationsvc.GenerationMediaObject{
				ID: resourceID, Ready: true, MimeType: "image/png", Size: 8,
			}, nil
		},
		Open: func(_ context.Context, _ generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A})), nil
		},
		ByteLimit: func() (int64, error) { return 1 << 20, nil },
	}
	if err := svc.hydrateTextMessageMedia(context.Background(), nil, "u1", &input, generationsvc.ProviderMediaHydrationPolicy{}, ops); err != nil {
		t.Fatalf("hydrateTextMessageMedia failed: %v", err)
	}
	hydratedParts, ok := input.Messages[0].Content.([]any)
	if !ok || len(hydratedParts) != 2 {
		t.Fatalf("hydrated content = %T, want []any", input.Messages[0].Content)
	}
	hydratedURL := hydratedParts[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	if !strings.HasPrefix(hydratedURL, "data:image/png;base64,") {
		t.Fatalf("hydrated url = %q, want data:image/png;base64,...", hydratedURL)
	}
}

func TestNotifyTaskTerminalOnlyFiresForTerminalStatuses(t *testing.T) {
	type call struct {
		id     string
		status taskstate.TaskStatus
	}
	var got []call
	svc := New(nil, Deps{
		Runtime: RuntimeDeps{
			OnTaskTerminal: func(taskID string, status taskstate.TaskStatus) {
				got = append(got, call{id: taskID, status: status})
			},
		},
	})
	svc.notifyTaskTerminal("", taskstate.TaskStatusSucceeded)
	svc.notifyTaskTerminal("t-run", taskstate.TaskStatusRunning)
	svc.notifyTaskTerminal("t-q", taskstate.TaskStatusQueued)
	svc.notifyTaskTerminal(" t-ok ", taskstate.TaskStatusSucceeded)
	svc.notifyTaskTerminal("t-fail", taskstate.TaskStatusFailed)
	svc.notifyTaskTerminal("t-cancel", taskstate.TaskStatusCancelled)
	if len(got) != 3 {
		t.Fatalf("got %d callbacks (%+v), want 3", len(got), got)
	}
	if got[0] != (call{id: "t-ok", status: taskstate.TaskStatusSucceeded}) ||
		got[1] != (call{id: "t-fail", status: taskstate.TaskStatusFailed}) ||
		got[2] != (call{id: "t-cancel", status: taskstate.TaskStatusCancelled}) {
		t.Fatalf("unexpected callbacks: %+v", got)
	}
}
