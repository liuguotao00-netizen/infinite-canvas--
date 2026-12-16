package service

import (
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/model"
)

func TestSelectStorageProviderDefaultsLocal(t *testing.T) {
	provider, err := selectStorageProvider(model.PrivateStorageSetting{})
	if err != nil {
		t.Fatalf("empty storage should default to local: %v", err)
	}
	if provider.ID != localStorageProviderID || provider.Type != model.StorageProviderTypeLocal {
		t.Fatalf("provider = %#v, want local disk", provider)
	}
}

func TestStorageEffectiveModeDefaultsServerLocal(t *testing.T) {
	if got := storageEffectiveMode(model.PrivateStorageSetting{}); got != "server_local" {
		t.Fatalf("mode = %q, want server_local", got)
	}
}

func TestResourceFileURLAndStorageKey(t *testing.T) {
	if ResourceFileURL("abc") != "/api/resources/abc/file" {
		t.Fatal(ResourceFileURL("abc"))
	}
	if ResourceStorageKey("abc") != "resource:abc" {
		t.Fatal(ResourceStorageKey("abc"))
	}
	if ParseResourceID("resource:abc-1") != "abc-1" {
		t.Fatal(ParseResourceID("resource:abc-1"))
	}
	if ParseResourceID("/api/resources/abc-1/file?x=1") != "abc-1" {
		t.Fatal(ParseResourceID("/api/resources/abc-1/file?x=1"))
	}
}

func TestLocalResourceObjectKeyShape(t *testing.T) {
	now, err := time.Parse(time.RFC3339, "2026-12-16T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	key := localResourceObjectKey("user-1", "image", "generated.png", "image/png", now)
	if !strings.HasPrefix(key, "users/user-1/image/2026/12/16/") || !strings.HasSuffix(key, ".png") {
		t.Fatalf("key = %q", key)
	}
}
