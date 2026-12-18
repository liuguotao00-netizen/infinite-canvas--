package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

func TestHydrateStorageKeyPreferURLUsesSignedURL(t *testing.T) {
	const signed = "https://cdn.example.com/obj-1.png"
	prevResolver := providerMediaURLResolver
	providerMediaURLResolver = func(object generationMediaObject) (string, error) {
		if object.ID != "obj-1" {
			t.Fatalf("resolve resource=%s", object.ID)
		}
		return signed, nil
	}
	t.Cleanup(func() { providerMediaURLResolver = prevResolver })
	withGenerationMediaBackend(t, func(userID, resourceID string) (generationMediaObject, error) {
		if userID != "user-1" || resourceID != "obj-1" {
			t.Fatalf("lookup user=%s resource=%s", userID, resourceID)
		}
		return generationMediaObject{
			ID: "obj-1", OwnerID: userID, MimeType: "image/png", Size: 8,
			Width: 32, Height: 32, Ready: true, ObjectStorage: true,
		}, nil
	}, func(generationMediaObject) (io.ReadCloser, error) {
		return nil, errors.New("prefer-url 不应读取字节")
	})

	input := generation.Input{
		Mode:            "image",
		ReferenceImages: []generation.Media{{StorageKey: "resource:obj-1"}},
	}
	if err := hydrateGenerationMedia("user-1", &input, providerMediaHydrationPolicy{preferURL: true}); err != nil {
		t.Fatal(err)
	}
	got := input.ReferenceImages[0]
	if got.URL != signed || got.DataURL != "" || got.MimeType != "image/png" || got.Bytes != 8 {
		t.Fatalf("hydrated media = %#v", got)
	}
}

func TestHydrateMaskForcesBytes(t *testing.T) {
	generationMediaMu.Lock()
	prevLimit := generationMediaByteLimit
	generationMediaByteLimit = func() int64 { return 1 << 20 }
	generationMediaMu.Unlock()
	t.Cleanup(func() {
		generationMediaMu.Lock()
		generationMediaByteLimit = prevLimit
		generationMediaMu.Unlock()
	})
	withGenerationMediaBackend(t, func(userID, resourceID string) (generationMediaObject, error) {
		return generationMediaObject{
			ID: resourceID, OwnerID: userID, MimeType: "image/png", Size: 3,
			Ready: true, ObjectStorage: true,
		}, nil
	}, func(generationMediaObject) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader([]byte("png"))), nil
	})

	input := generation.Input{
		Mode: "image",
		Mask: &generation.Media{StorageKey: "resource:mask", URL: "https://cdn.example.com/stale.png"},
	}
	if err := hydrateGenerationMedia("user-1", &input, providerMediaHydrationPolicy{preferURL: true}); err != nil {
		t.Fatal(err)
	}
	if input.Mask.URL != "" || !strings.HasPrefix(input.Mask.DataURL, "data:image/png;base64,") {
		t.Fatalf("mask = %#v", input.Mask)
	}
}

func TestResolveReferenceMediaTransport(t *testing.T) {
	channel := &generation.ReferenceMediaTransport{Image: "url", Audio: "inherit", Video: "base64"}
	override := &generation.ReferenceMediaTransport{Image: "inherit", Audio: "base64", Video: "protocol"}
	got := resolveReferenceMediaTransport(channel, override)
	if got.Image != "url" || got.Audio != "base64" || got.Video != "" {
		t.Fatalf("resolved = %#v", got)
	}
	if _, err := normalizeReferenceMediaTransport(&generation.ReferenceMediaTransport{Image: "ftp"}); err == nil {
		t.Fatal("expected invalid transport")
	}
}

func TestValidateMediaTransportRequestRejectsFiles(t *testing.T) {
	input := generation.Input{
		Mode:            "image",
		Config:          generation.Config{ResolvedMediaTransport: generation.ReferenceMediaTransport{Image: "url"}},
		ReferenceImages: []generation.Media{{URL: "https://cdn.example.com/a.png"}},
	}
	if err := validateMediaTransportRequest(protocol.RequestSpec{ContentType: "application/json"}, input); err != nil {
		t.Fatal(err)
	}
	if err := validateMediaTransportRequest(protocol.RequestSpec{ContentType: "multipart/form-data", Files: []protocol.RequestFilePart{{Name: "image"}}}, input); err == nil {
		t.Fatal("expected multipart rejection")
	}
	if err := validateReferenceTransportProtocol(context.Background(), input); err == nil {
		t.Fatal("expected missing protocol adapter")
	}
}

func TestCompileCanvasPromptSkipsVideo(t *testing.T) {
	video := generation.Input{
		Mode: "video", Prompt: "shot {{name}}",
		Metadata: map[string]interface{}{
			"promptTemplateOperation": promptOperationStoryboardFirstFrame,
			"promptTemplateVariables": map[string]interface{}{"name": "rain", "continuityFromPreviousShot": "door"},
		},
	}
	if err := compileCanvasPrompt(&video); err != nil {
		t.Fatal(err)
	}
	if video.Prompt != "shot {{name}}" {
		t.Fatalf("video prompt = %q", video.Prompt)
	}
	image := generation.Input{
		Mode: "image", Prompt: "frame {{name}}",
		Metadata: video.Metadata,
	}
	if err := compileCanvasPrompt(&image); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(image.Prompt, "frame rain") || !strings.Contains(image.Prompt, "承接上镜：door") {
		t.Fatalf("image prompt = %q", image.Prompt)
	}
}

func TestApplyGenerationStyleProfile(t *testing.T) {
	input := generation.Input{
		Mode: "image", Prompt: "一只猫", Config: generation.Config{Model: "demo"},
		Metadata: map[string]interface{}{
			"styleProfileJson": `{"schemaVersion":1,"presetId":"ink","title":"水墨","prompt":"水墨晕染","assets":[]}`,
		},
	}
	if err := applyGenerationStyleProfile(&input); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(input.Prompt, "【项目画风执行规范】") || !strings.Contains(input.Prompt, "水墨晕染") {
		t.Fatalf("prompt = %q", input.Prompt)
	}
}

func withGenerationMediaBackend(t *testing.T, load func(string, string) (generationMediaObject, error), open func(generationMediaObject) (io.ReadCloser, error)) {
	t.Helper()
	generationMediaMu.Lock()
	prevLoad, prevOpen := loadGenerationMediaObject, openGenerationMediaObject
	loadGenerationMediaObject = load
	openGenerationMediaObject = open
	generationMediaMu.Unlock()
	t.Cleanup(func() {
		generationMediaMu.Lock()
		loadGenerationMediaObject, openGenerationMediaObject = prevLoad, prevOpen
		generationMediaMu.Unlock()
	})
}
