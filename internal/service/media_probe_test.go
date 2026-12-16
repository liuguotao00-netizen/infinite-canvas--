package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"mfncanvas/internal/model"
)

func requireFFprobe(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe 未安装，跳过真实媒体探测用例")
	}
}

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
			info, err := parseMediaProbeOutput([]byte(tc.raw))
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
	if _, err := parseMediaProbeOutput([]byte("not json")); err == nil {
		t.Fatal("invalid probe output: want error")
	}
}

func TestProbeMediaFileReadsAudioDuration(t *testing.T) {
	requireFFprobe(t)
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg 未安装，跳过真实媒体探测用例")
	}
	path := filepath.Join(t.TempDir(), "audio.wav")
	if output, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", "2", path).CombinedOutput(); err != nil {
		t.Fatalf("generate test audio: %v %s", err, output)
	}
	info, err := probeMediaFile(context.Background(), path)
	if err != nil || info.DurationMs != 2000 || info.Width != 0 || info.Height != 0 {
		t.Fatalf("audio probe = %+v, error = %v", info, err)
	}
}

func TestApplyStoredMediaProbeFillsVideoSpec(t *testing.T) {
	requireFFprobe(t)
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg 未安装，跳过真实媒体探测用例")
	}
	path := filepath.Join(t.TempDir(), "generated.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "lavfi", "-i", "color=c=red:s=768x1344:r=30",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo",
		"-t", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest",
		"-movflags", "+faststart", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate test video: %v %s", err, output)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{Kind: "video", Provider: "local"}
	applyStoredMediaProbe(&resource, data)
	if resource.Width != 768 || resource.Height != 1344 || resource.DurationMs < 900 {
		t.Fatalf("probed = %dx%d %dms, want 768x1344 ~1000ms", resource.Width, resource.Height, resource.DurationMs)
	}
}
