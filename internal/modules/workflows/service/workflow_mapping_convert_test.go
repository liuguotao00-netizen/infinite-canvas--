package service

import "testing"

func TestWorkflowVideoResolutionPixelsAndDimensionsRejectLegacyAliases(t *testing.T) {
	validCases := []struct {
		input string
		want  int
	}{
		{"480p", 480},
		{"720p", 720},
		{"1080P", 1080},
		{"2160p", 2160},
		{"720", 720},
		{"2k", 1440},
		{"2K", 1440},
		{"4k", 2160},
		{"4K", 2160},
		{"auto", 720},
		{"default", 720},
	}
	for _, tc := range validCases {
		if got := workflowVideoResolutionPixels(tc.input); got != tc.want {
			t.Fatalf("workflowVideoResolutionPixels(%q) = %d, want %d", tc.input, got, tc.want)
		}
	}

	// 已移除旧别名 low/medium/high，均不得再映射为有效分辨率。
	for _, legacy := range []string{"low", "LOW", "medium", "MEDIUM", "high", "HIGH", "", "*", "ultra", "0p", "-480p"} {
		if got := workflowVideoResolutionPixels(legacy); got != 0 {
			t.Fatalf("workflowVideoResolutionPixels(%q) = %d, want 0", legacy, got)
		}
		if dims, ok := workflowVideoDimensions("16:9", legacy); ok || dims != ([2]int{}) {
			t.Fatalf("workflowVideoDimensions(16:9, %q) = (%v, %v), want zero/false", legacy, dims, ok)
		}
	}

	// 标准分辨率结合画幅比例应准确输出偶数像素尺寸。
	dims, ok := workflowVideoDimensions("16:9", "1080p")
	if !ok || dims != ([2]int{1920, 1080}) {
		t.Fatalf("workflowVideoDimensions(16:9, 1080p) = (%v, %v), want ([1920 1080], true)", dims, ok)
	}
	dims4k, ok := workflowVideoDimensions("9:16", "4k")
	if !ok || dims4k != ([2]int{2160, 3840}) {
		t.Fatalf("workflowVideoDimensions(9:16, 4k) = (%v, %v), want ([2160 3840], true)", dims4k, ok)
	}
}
