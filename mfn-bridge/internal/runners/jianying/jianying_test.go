package jianying

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildDraftWritesValidJianyingBundle(t *testing.T) {
	dir := t.TempDir()
	srcClip := filepath.Join(t.TempDir(), "shot01.mp4")
	if err := os.WriteFile(srcClip, []byte("fake-mp4-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	zipOut := filepath.Join(t.TempDir(), "ep01.zip")
	res, err := BuildDraft(dir, DraftArgs{
		DraftName: "主图带货成片01",
		Videos:    []Clip{{ID: "c1", Filename: "shot01.mp4", DurationSec: 4.5}},
		Subtitles: []Subtitle{{Text: "高透防烫双层玻璃设计", StartSec: 0, EndSec: 2.5}},
	}, map[string]string{"shot01.mp4": srcClip}, zipOut)
	if err != nil {
		t.Fatal(err)
	}
	if res.VideoCount != 1 || res.SubtitleCount != 1 || res.Width != 1080 || res.Height != 1920 {
		t.Fatalf("unexpected draft result: %#v", res)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "主图带货成片01", "draft_content.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid draft_content.json: %v", err)
	}
	if _, err := os.Stat(zipOut); err != nil {
		t.Fatalf("expected zip bundle at %s: %v", zipOut, err)
	}
}

func TestBuildDraftPreventsDotTraversal(t *testing.T) {
	parentDir := t.TempDir()
	draftsDir := filepath.Join(parentDir, "drafts")
	if err := os.MkdirAll(draftsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, malicious := range []string{"..", "...", ".", "   ", "../escape", `..\escape`} {
		res, err := BuildDraft(draftsDir, DraftArgs{
			DraftName: malicious,
			Subtitles: []Subtitle{{Text: "防穿越测试", StartSec: 0, EndSec: 1}},
		}, nil, "")
		if err != nil {
			t.Fatalf("BuildDraft(%q) returned unexpected error: %v", malicious, err)
		}
		if res.DraftName == "" || res.DraftName == "." || res.DraftName == ".." || strings.Trim(res.DraftName, ".") == "" {
			t.Fatalf("unsafe resolved DraftName %q for input %q", res.DraftName, malicious)
		}
		if (malicious == ".." || malicious == "..." || malicious == "." || strings.TrimSpace(malicious) == "") && !strings.HasPrefix(res.DraftName, "mfn-draft-") {
			t.Fatalf("expected fallback mfn-draft-* for %q, got %q", malicious, res.DraftName)
		}
		if _, err := os.Stat(filepath.Join(parentDir, "draft_content.json")); err == nil {
			t.Fatalf("traversal wrote draft_content.json into parent dir for input %q", malicious)
		}
		if _, err := os.Stat(filepath.Join(draftsDir, res.DraftName, "draft_content.json")); err != nil {
			t.Fatalf("expected draft inside draftsDir for %q, stat err: %v", malicious, err)
		}
	}
}
