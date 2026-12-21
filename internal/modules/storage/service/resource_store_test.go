package service

import (
	"strings"
	"testing"
	"time"
)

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
	key := LocalResourceObjectKey("user-1", "image", "generated.png", "image/png", now)
	if !strings.HasPrefix(key, "users/user-1/image/2026/12/16/") || !strings.HasSuffix(key, ".png") {
		t.Fatalf("key = %q", key)
	}
}
