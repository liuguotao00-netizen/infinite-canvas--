package comfyui

import (
	"testing"
)

func TestValidateComfyOutputFilenameRejectsTraversal(t *testing.T) {
	for _, bad := range []string{
		"",
		"   ",
		".",
		"..",
		"...",
		"../evil.png",
		`..\evil.png`,
		"sub/evil.png",
		`sub\evil.png`,
		"/etc/passwd",
	} {
		if got, err := validateComfyOutputFilename(bad); err == nil {
			t.Fatalf("expected filename %q to be rejected, got %q", bad, got)
		}
	}

	got, err := validateComfyOutputFilename("ComfyUI_00001_.png")
	if err != nil || got != "ComfyUI_00001_.png" {
		t.Fatalf("expected valid filename to pass, got (%q, %v)", got, err)
	}
}
