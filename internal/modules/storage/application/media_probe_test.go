package application

import (
	"context"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func requireFFprobe(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe 未安装，跳过真实媒体探测用例")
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
	resource := storagedto.Resource{Kind: "video", Provider: "local"}
	applyStoredMediaProbe(&resource, data)
	if resource.Width != 768 || resource.Height != 1344 || resource.DurationMs < 900 {
		t.Fatalf("probed = %dx%d %dms, want 768x1344 ~1000ms", resource.Width, resource.Height, resource.DurationMs)
	}
}
