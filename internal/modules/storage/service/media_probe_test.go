package service

import (
	"testing"
)

func TestParseMediaProbeOutput(t *testing.T) {
	cases := []struct {
		name          string
		raw           string
		width, height int
		durationMs    int64
		aigc          string
	}{
		{"video with tags", `{"streams":[{"width":768,"height":1344}],"format":{"duration":"5.041000","tags":{"AIGC":"{\"Label\":\"1\"}"}}}`, 768, 1344, 5041, `{"Label":"1"}`},
		{"rotated display swaps dimensions", `{"streams":[{"width":1920,"height":1080,"side_data_list":[{"rotation":-90}]}],"format":{"duration":"1.0"}}`, 1080, 1920, 1000, ""},
		{"audio only keeps unknown dimensions", `{"streams":[],"format":{"duration":"1.500000","tags":{"aigc":"x"}}}`, 0, 0, 1500, "x"},
		{"unknown duration and absurd size", `{"streams":[{"width":99999,"height":2}],"format":{"duration":"N/A"}}`, 0, 0, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, err := ParseMediaProbeOutput([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if info.Width != tc.width || info.Height != tc.height || info.DurationMs != tc.durationMs {
				t.Fatalf("info = %dx%d %dms, want %dx%d %dms", info.Width, info.Height, info.DurationMs, tc.width, tc.height, tc.durationMs)
			}
			if got := mediaProbeTag(info.Tags, "AIGC"); got != tc.aigc {
				t.Fatalf("AIGC tag = %q, want %q", got, tc.aigc)
			}
		})
	}
	if _, err := ParseMediaProbeOutput([]byte("not json")); err == nil {
		t.Fatal("invalid probe output: want error")
	}
}
