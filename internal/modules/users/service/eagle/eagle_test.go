package eagle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateEagleBaseURL(t *testing.T) {
	t.Run("accepts loopback default port", func(t *testing.T) {
		for _, raw := range []string{"", "http://127.0.0.1:41595", "http://localhost:41595/", "http://[::1]:41595"} {
			parsed, err := validateEagleBaseURL(raw)
			if err != nil {
				t.Fatalf("validateEagleBaseURL(%q) error = %v", raw, err)
			}
			if parsed.Path != "" || parsed.RawQuery != "" {
				t.Fatalf("validateEagleBaseURL(%q) should strip path/query, got %+v", raw, parsed)
			}
		}
	})
	t.Run("rejects non loopback or custom port or credentials", func(t *testing.T) {
		for _, raw := range []string{
			"https://127.0.0.1:41595",
			"http://example.com:41595",
			"http://10.0.0.2:41595",
			"http://127.0.0.1:41596",
			"http://user:pass@127.0.0.1:41595",
			"http://127.0.0.1:41595/api?x=1",
			"http://127.0.0.1:41595/path",
		} {
			if _, err := validateEagleBaseURL(raw); err == nil {
				t.Fatalf("validateEagleBaseURL(%q) expected error", raw)
			}
		}
	})
}

func TestIsEagleMediaDataURL(t *testing.T) {
	for _, value := range []string{
		"data:image/png;base64,AAAA",
		"data:video/mp4;base64,AAAA",
		"data:audio/mpeg;base64,AAAA",
	} {
		if !isEagleMediaDataURL(value) {
			t.Fatalf("expected media data URL accepted: %q", value)
		}
	}
	for _, value := range []string{
		"",
		"http://127.0.0.1/a.png",
		"data:,raw",
		"data:text/html;base64,AAAA",
		"data:application/octet-stream;base64,AAAA",
		"data:image/png;base64",
	} {
		if isEagleMediaDataURL(value) {
			t.Fatalf("expected non-media data URL rejected: %q", value)
		}
	}
}

func TestEagleOriginalPathStaysInsideItemDirectory(t *testing.T) {
	library := t.TempDir()
	itemDir := filepath.Join(library, "images", "item-1.info")
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(itemDir, "photo.jpg")
	thumbnail := filepath.Join(itemDir, "photo_thumbnail.jpg")
	if err := os.WriteFile(original, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(thumbnail, []byte("thumb"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := eagleOriginalPath(thumbnail, "item-1", library)
	if err != nil {
		t.Fatalf("eagleOriginalPath error = %v", err)
	}
	if got != original {
		t.Fatalf("eagleOriginalPath = %q, want %q", got, original)
	}

	outside := filepath.Join(t.TempDir(), "secret.jpg")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := eagleOriginalPath(outside, "item-1", library); err == nil {
		t.Fatal("expected path outside library item dir to be rejected")
	}
	if _, err := eagleOriginalPath(thumbnail, "../escape", library); err == nil {
		t.Fatal("expected item id traversal to be rejected")
	}
}

func TestFlattenEagleFolders(t *testing.T) {
	folders := flattenEagleFolders([]EagleFolder{
		{ID: "root", Name: "Root", Children: []EagleFolder{{ID: "child", Name: "Child"}}},
		{ID: "other", Name: "Other"},
	}, "")
	if len(folders) != 3 {
		t.Fatalf("flattenEagleFolders len = %d, want 3", len(folders))
	}
	if folders[0].ID != "root" || folders[0].ParentID != "" || folders[1].ID != "child" || folders[1].ParentID != "root" {
		t.Fatalf("unexpected flattened order: %+v", folders)
	}
	if folders[0].Children != nil {
		t.Fatalf("flattened folder should not retain children: %+v", folders[0])
	}
}
