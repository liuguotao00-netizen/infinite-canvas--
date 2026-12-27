package application

import (
	"context"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/config"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func requireMediaBinary(t *testing.T, name string) {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("CI 环境下 %s 未安装，禁止跳过真实媒体探测用例", name)
		}
		t.Skipf("%s 未安装，跳过真实媒体探测用例", name)
	}
}

func TestProbeMediaFileReadsAudioDuration(t *testing.T) {
	requireMediaBinary(t, "ffprobe")
	requireMediaBinary(t, "ffmpeg")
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
	requireMediaBinary(t, "ffprobe")
	requireMediaBinary(t, "ffmpeg")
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

func TestProbeMediaFileRejectsHLSAndFFConcatPlaylists(t *testing.T) {
	requireMediaBinary(t, "ffprobe")
	dir := t.TempDir()

	hlsPath := filepath.Join(dir, "evil.m3u8")
	if err := os.WriteFile(hlsPath, []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:5.0,\nhttp://127.0.0.1:1/secret.ts\n#EXT-X-ENDLIST\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := probeMediaFile(context.Background(), hlsPath); err == nil {
		t.Fatal("ffprobe must reject HLS playlist under format/protocol whitelist")
	}

	concatPath := filepath.Join(dir, "evil.ffconcat")
	if err := os.WriteFile(concatPath, []byte("ffconcat version 1.0\nfile '/etc/hosts'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := probeMediaFile(context.Background(), concatPath); err == nil {
		t.Fatal("ffprobe must reject ffconcat playlist under format/protocol whitelist")
	}
}

func TestProbeMediaFilePassesProtocolAndFormatWhitelists(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake ffprobe requires unix")
	}
	binDir := t.TempDir()
	argsFile := filepath.Join(binDir, "ffprobe-args.txt")
	fakeProbe := filepath.Join(binDir, "ffprobe")
	script := `#!/bin/sh
echo "$@" > "` + argsFile + `"
printf '{"streams":[{"width":640,"height":360}],"format":{"duration":"1.5"}}'
`
	if err := os.WriteFile(fakeProbe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	mediaPath := filepath.Join(binDir, "clip.mp4")
	if err := os.WriteFile(mediaPath, []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p'}, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := probeMediaFile(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("probeMediaFile failed: %v", err)
	}
	if info.Width != 640 || info.Height != 360 || info.DurationMs != 1500 {
		t.Fatalf("probe info = %+v", info)
	}
	rawArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(rawArgs)
	wantProto := "-protocol_whitelist file,pipe"
	wantFormat := "-format_whitelist mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mpeg,ogg,mp3,wav,flac,aac,aiff,amr,ac3,caf"
	if !strings.Contains(args, wantProto) || !strings.Contains(args, wantFormat) {
		t.Fatalf("ffprobe args missing whitelists: %q", args)
	}
	if strings.Index(args, wantProto) > strings.Index(args, mediaPath) || strings.Index(args, wantFormat) > strings.Index(args, mediaPath) {
		t.Fatalf("whitelists must precede input path: %q", args)
	}
}

func TestPrepareCanvasVideoFFmpegNeverWritesDotCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake binaries require unix")
	}
	prevCanvasFFmpeg := config.Cfg.CanvasVideoFFmpegPath
	prevFFmpeg := config.Cfg.FFmpegPath
	prevFFprobe := config.Cfg.FFprobePath
	t.Cleanup(func() {
		config.Cfg.CanvasVideoFFmpegPath = prevCanvasFFmpeg
		config.Cfg.FFmpegPath = prevFFmpeg
		config.Cfg.FFprobePath = prevFFprobe
	})

	roRoot := t.TempDir()
	cacheDir := filepath.Join(roRoot, ".cache")
	t.Setenv("HOME", roRoot)
	t.Setenv("XDG_CACHE_HOME", cacheDir)
	t.Setenv("PATH", t.TempDir())
	config.Cfg.CanvasVideoFFmpegPath = ""
	config.Cfg.FFmpegPath = ""
	config.Cfg.FFprobePath = ""

	if _, err := (MediaClient{}).PrepareCanvasVideoFFmpeg(context.Background()); err == nil {
		t.Fatal("expected error when ffmpeg is absent from config and PATH")
	}
	if _, statErr := os.Stat(cacheDir); !os.IsNotExist(statErr) {
		t.Fatalf("PrepareCanvasVideoFFmpeg must never create .cache directory, statErr=%v", statErr)
	}

	// 配置 FFMPEG_PATH 与 FFPROBE_PATH 后应直接解析该路径。
	binDir := t.TempDir()
	fakeFFmpeg := filepath.Join(binDir, "custom-ffmpeg")
	fakeFFprobe := filepath.Join(binDir, "custom-ffprobe")
	if err := os.WriteFile(fakeFFmpeg, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fakeFFprobe, []byte("#!/bin/sh\nprintf '{\"streams\":[{\"width\":320,\"height\":240}],\"format\":{\"duration\":\"2.0\"}}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	config.Cfg.FFmpegPath = fakeFFmpeg
	config.Cfg.FFprobePath = fakeFFprobe

	gotFFmpeg, err := (MediaClient{}).PrepareCanvasVideoFFmpeg(context.Background())
	if err != nil || gotFFmpeg != fakeFFmpeg {
		t.Fatalf("PrepareCanvasVideoFFmpeg = (%q, %v), want %q", gotFFmpeg, err, fakeFFmpeg)
	}
	mediaPath := filepath.Join(binDir, "sample.mp4")
	if err := os.WriteFile(mediaPath, []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p'}, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := probeMediaFile(context.Background(), mediaPath)
	if err != nil || info.Width != 320 || info.Height != 240 || info.DurationMs != 2000 {
		t.Fatalf("probeMediaFile via FFPROBE_PATH = (%+v, %v)", info, err)
	}
}
