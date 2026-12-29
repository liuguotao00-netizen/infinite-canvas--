package canvas

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"mfncanvas/internal/platform/config"
)

// realFFmpegBinary 定位真实 FFmpeg：优先使用 CANVAS_VIDEO_FFMPEG_PATH，其次 PATH 中的 ffmpeg。
// 本机未安装时跳过；CI 会安装 FFmpeg 以确保真实解码集成测试实际执行。
func realFFmpegBinary(t *testing.T) string {
	t.Helper()
	candidates := []string{}
	if configured := strings.TrimSpace(os.Getenv("CANVAS_VIDEO_FFMPEG_PATH")); configured != "" {
		candidates = append(candidates, configured)
	}
	if found, err := exec.LookPath("ffmpeg"); err == nil {
		candidates = append(candidates, found)
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return candidate
		}
	}
	if os.Getenv("CI") == "true" {
		t.Fatalf("CI 环境下未找到真实 ffmpeg，禁止跳过真实视频解码集成测试")
	}
	t.Skip("未找到真实 ffmpeg，跳过真实视频解码集成测试")
	return ""
}

func generateRealFFmpegVideo(t *testing.T, ffmpeg string, inputArgs []string, extraFilters ...[]string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "clip.mp4")
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	args = append(args, inputArgs...)
	for _, filter := range extraFilters {
		args = append(args, filter...)
	}
	args = append(args, "-c:v", "mpeg4", "-q:v", "3", "-pix_fmt", "yuv420p", "-movflags", "+faststart", target)
	cmd := exec.Command(ffmpeg, args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成测试视频失败: %v\n%s", err, output)
	}
	return target
}

func realFFmpegSolidVideo(t *testing.T, ffmpeg, color string, seconds, fps int) string {
	t.Helper()
	return generateRealFFmpegVideo(t, ffmpeg, []string{
		"-f", "lavfi", "-i", "color=c=" + color + ":s=160x90:r=" + itoaTest(fps) + ":d=" + itoaTest(seconds),
	})
}

func realFFmpegTestsrcVideo(t *testing.T, ffmpeg string, seconds, fps int) string {
	t.Helper()
	return generateRealFFmpegVideo(t, ffmpeg, []string{
		"-f", "lavfi", "-i", "testsrc2=s=160x90:r=" + itoaTest(fps) + ":d=" + itoaTest(seconds),
	})
}

func realFFmpegTwoColorVideo(t *testing.T, ffmpeg, firstColor string, firstSeconds int, secondColor string, secondSeconds int) string {
	t.Helper()
	return generateRealFFmpegVideo(t, ffmpeg, []string{
		"-f", "lavfi", "-i", "color=c=" + firstColor + ":s=160x90:r=1:d=" + itoaTest(firstSeconds),
		"-f", "lavfi", "-i", "color=c=" + secondColor + ":s=160x90:r=1:d=" + itoaTest(secondSeconds),
	}, []string{"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0"})
}

func itoaTest(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func newRealFFmpegVideoAnalyses(ffmpeg string) *VideoAnalyses {
	return NewVideoAnalyses(func(context.Context) (string, error) { return ffmpeg, nil }, nil)
}

func startRealVideoSession(t *testing.T, v *VideoAnalyses, owner, path string) CanvasVideoAnalysis {
	t.Helper()
	input, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	analysis, err := v.Start(context.Background(), owner, input, "", nil)
	if err != nil {
		t.Fatalf("start real video session: %v", err)
	}
	return analysis
}

func decodeJPEGFrame(t *testing.T, jpegBytes []byte) imagePoint {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		t.Fatalf("真实 FFmpeg 输出的帧不是有效 JPEG: %v", err)
	}
	bounds := img.Bounds()
	r, g, b, _ := img.At(bounds.Min.X+bounds.Dx()/2, bounds.Min.Y+bounds.Dy()/2).RGBA()
	return imagePoint{R: int(r >> 8), G: int(g >> 8), B: int(b >> 8)}
}

type imagePoint struct{ R, G, B int }

func TestRealFFmpegVideoAnalysisSessionFramesAndRelease(t *testing.T) {
	ffmpeg := realFFmpegBinary(t)
	input := realFFmpegTestsrcVideo(t, ffmpeg, 6, 10)
	v := newRealFFmpegVideoAnalyses(ffmpeg)
	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)
	t.Cleanup(v.Close)

	analysis := startRealVideoSession(t, v, "owner", input)
	if analysis.DurationMs != 6000 {
		t.Fatalf("真实视频时长 = %d, want 6000", analysis.DurationMs)
	}
	dir := videoAnalysesDir(v, analysis.ID)
	if dir == "" {
		t.Fatal("missing session temp dir")
	}

	// detailed 模式每 0.5 秒一帧：0..4000ms 应取 0/500/1000/1500/2000/2500/3000/3500ms 共 8 帧。
	detailed, err := v.Frames(context.Background(), "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 4000, Detailed: true})
	if err != nil {
		t.Fatalf("frames detailed: %v", err)
	}
	if len(detailed.Frames) != 8 || detailed.NextMs != nil {
		t.Fatalf("detailed frames=%d next=%v", len(detailed.Frames), detailed.NextMs)
	}
	for index, frame := range detailed.Frames {
		want := int64(index * 500)
		if frame.TimestampMs != want {
			t.Fatalf("frame[%d] timestamp=%d want %d", index, frame.TimestampMs, want)
		}
		if len(frame.JPEG) < 4 || frame.Digest == "" || frame.JPEG[0] != 0xFF || frame.JPEG[1] != 0xD8 {
			t.Fatalf("frame[%d] invalid jpeg/digest: bytes=%d digest=%q", index, len(frame.JPEG), frame.Digest)
		}
	}
	decodeJPEGFrame(t, detailed.Frames[0].JPEG)
	if detailed.LastFrameUs == nil || *detailed.LastFrameUs != 3_500_000 {
		t.Fatalf("lastFrameUs=%v", detailed.LastFrameUs)
	}

	// 第二段窗口从 4000ms 到 6000ms，非 detailed 每秒一帧：4000/5000ms。
	second, err := v.Frames(context.Background(), "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 4000, EndMs: 6000})
	if err != nil {
		t.Fatalf("frames second: %v", err)
	}
	if len(second.Frames) != 2 || second.Frames[0].TimestampMs != 4000 || second.Frames[1].TimestampMs != 5000 || second.NextMs != nil {
		t.Fatalf("second batch=%+v", second.Frames)
	}

	// 短区间原帧：≤250ms 使用 0.1 秒间隔，1000..1200ms 应取 2 帧且都落在区间内。
	original, err := v.Frames(context.Background(), "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 1000, EndMs: 1200, Original: true})
	if err != nil {
		t.Fatalf("frames original: %v", err)
	}
	if len(original.Frames) != 2 || original.Frames[0].TimestampMs != 1000 || original.Frames[1].TimestampMs != 1100 {
		t.Fatalf("original frames=%+v", original.Frames)
	}

	// 请求取消不应破坏会话；取消后仍可继续取帧。
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := v.Frames(cancelled, "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled frames err=%v", err)
	}
	if _, err := v.Frames(context.Background(), "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); err != nil {
		t.Fatalf("frames after request cancel: %v", err)
	}

	v.End("owner", analysis.ID)
	if _, err := v.Frames(context.Background(), "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); !errors.Is(err, ErrCanvasVideoAnalysisNotFound) {
		t.Fatalf("frames after close err=%v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("temp dir not removed: %v", err)
	}
	v.End("owner", analysis.ID)
	if entries, err := os.ReadDir(tmpRoot); err != nil || len(entries) != 0 {
		t.Fatalf("临时目录未释放: entries=%v err=%v", entries, err)
	}
}

func TestRealFFmpegVideoLongTailAndStaticDigests(t *testing.T) {
	ffmpeg := realFFmpegBinary(t)
	v := newRealFFmpegVideoAnalyses(ffmpeg)
	t.Cleanup(v.Close)

	t.Run("long video tail after frame 48", func(t *testing.T) {
		input := realFFmpegTwoColorVideo(t, ffmpeg, "blue", 48, "red", 12)
		analysis := startRealVideoSession(t, v, "long", input)
		defer v.End("long", analysis.ID)
		if analysis.DurationMs != 60000 {
			t.Fatalf("duration=%d want 60000", analysis.DurationMs)
		}
		var frames []CanvasVideoAnalysisFrame
		for start := int64(0); start < analysis.DurationMs; start += 4000 {
			end := start + 4000
			if end > analysis.DurationMs {
				end = analysis.DurationMs
			}
			batch, err := v.Frames(context.Background(), "long", analysis.ID, CanvasVideoFrameWindow{StartMs: start, EndMs: end})
			if err != nil {
				t.Fatalf("window %d-%d: %v", start, end, err)
			}
			if len(batch.Frames) != 4 {
				t.Fatalf("window %d-%d frames=%d", start, end, len(batch.Frames))
			}
			frames = append(frames, batch.Frames...)
		}
		if len(frames) != 60 {
			t.Fatalf("frames=%d want 60", len(frames))
		}
		if frames[48].TimestampMs != 48000 {
			t.Fatalf("frame[48] timestamp=%d", frames[48].TimestampMs)
		}
		before := decodeJPEGFrame(t, frames[0].JPEG)
		after := decodeJPEGFrame(t, frames[56].JPEG)
		if before.R > 120 || before.B < 150 {
			t.Fatalf("前 48 秒应保持蓝色画面: %+v", before)
		}
		if after.R < 150 || after.B > 120 {
			t.Fatalf("第 48 帧之后应出现红色独有画面: %+v", after)
		}
	})

	t.Run("static frames keep identical digest", func(t *testing.T) {
		input := realFFmpegSolidVideo(t, ffmpeg, "green", 10, 5)
		analysis := startRealVideoSession(t, v, "static", input)
		defer v.End("static", analysis.ID)
		first, err := v.Frames(context.Background(), "static", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 4000})
		if err != nil {
			t.Fatal(err)
		}
		second, err := v.Frames(context.Background(), "static", analysis.ID, CanvasVideoFrameWindow{StartMs: 4000, EndMs: 8000})
		if err != nil {
			t.Fatal(err)
		}
		if len(first.Frames) != 4 || len(second.Frames) != 4 {
			t.Fatalf("static frames=%d/%d", len(first.Frames), len(second.Frames))
		}
		for _, frame := range append(first.Frames, second.Frames...) {
			if frame.Digest != first.Frames[0].Digest {
				t.Fatalf("静态画面 digest 不稳定: %s vs %s", frame.Digest, first.Frames[0].Digest)
			}
		}
	})
}

func TestRealFFmpegVideoCancellationDuringExtractionReleasesProcess(t *testing.T) {
	ffmpeg := realFFmpegBinary(t)
	input := realFFmpegSolidVideo(t, ffmpeg, "blue", 2, 2)
	v := newRealFFmpegVideoAnalyses(ffmpeg)
	t.Cleanup(v.Close)
	analysis := startRealVideoSession(t, v, "cancel", input)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := v.Frames(ctx, "cancel", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 2000}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled frames err=%v", err)
	}
	// 请求取消后会话仍可正常关闭，临时目录最终释放。
	dir := videoAnalysesDir(v, analysis.ID)
	v.End("cancel", analysis.ID)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("temp dir not removed: %v", err)
	}
}

func TestCanvasVideoOriginalSpacingUses100ms(t *testing.T) {
	// 通过伪 FFmpeg 捕获 filter 中的 spacing，确保短区间 Original 不再使用 1 秒间隔。
	script := filepath.Join(t.TempDir(), "fake-ffmpeg")
	body := `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "null" ]; then
    printf '  Duration: 00:00:05.00, start: 0.000000, bitrate: 1 kb/s\n' >&2
    exit 0
  fi
done
filter=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-vf" ]; then filter="$arg"; fi
  prev="$arg"
done
printf '%s\n' "$filter" > "$FILTER_CAPTURE"
printf '%s\r\n' '--canvas_frame'
printf '%s\r\n' 'Content-Type: image/jpeg'
printf '%s\r\n' 'Content-Length: 4'
printf '\r\n'
printf '\377\330\377\331'
printf '\r\n'
printf 'n: 0 pts: 1000000 pts_time: 1\n' >&2
printf '%s\r\n' '--canvas_frame--'
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	capture := filepath.Join(t.TempDir(), "filter.txt")
	t.Setenv("FILTER_CAPTURE", capture)
	v := NewVideoAnalyses(func(context.Context) (string, error) { return script, nil }, nil)
	t.Cleanup(v.Close)
	analysis, err := v.Start(context.Background(), "spacing", strings.NewReader("video"), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Frames(context.Background(), "spacing", analysis.ID, CanvasVideoFrameWindow{StartMs: 1000, EndMs: 1200, Original: true}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	filter := string(raw)
	if !strings.Contains(filter, "gte(pts-prev_selected_pts,100000)") {
		t.Fatalf("original filter spacing not 100ms: %s", filter)
	}
	v.End("spacing", analysis.ID)
}

func TestCanvasVideoDurationProbeTimeoutDoesNotLeak(t *testing.T) {
	// 真实视频会话关闭后不应在 TMPDIR 留下目录；超时清理由伪 FFmpeg 覆盖，这里补充真实文件释放检查。
	ffmpeg := realFFmpegBinary(t)
	input := realFFmpegSolidVideo(t, ffmpeg, "red", 1, 2)
	v := newRealFFmpegVideoAnalyses(ffmpeg)
	v.timeout = 50 * time.Millisecond
	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)
	analysis := startRealVideoSession(t, v, "cleanup", input)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		active, ownerCount, entries := videoAnalysesCounts(v, "cleanup")
		if active == 0 && ownerCount == 0 && entries == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if active, ownerCount, entries := videoAnalysesCounts(v, "cleanup"); active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("timeout did not release: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}
	if entries, err := os.ReadDir(tmpRoot); err != nil || len(entries) != 0 {
		t.Fatalf("timeout did not remove temp dir: entries=%v err=%v", entries, err)
	}
	if v.lookup("cleanup", analysis.ID) != nil {
		t.Fatal("timed out real session still visible")
	}
}

func TestCappedBufferTruncatesAtLimitWithoutShortWrite(t *testing.T) {
	buf := &cappedBuffer{max: 16}
	n, err := buf.Write([]byte("0123456789"))
	if err != nil || n != 10 {
		t.Fatalf("first write = (%d, %v), want (10, nil)", n, err)
	}
	n, err = buf.Write([]byte("abcdefghijkl"))
	if err != nil || n != 12 {
		t.Fatalf("second write = (%d, %v), want (12, nil)", n, err)
	}
	if got := buf.String(); got != "0123456789abcdef" || len(got) != 16 {
		t.Fatalf("capped content = %q (len=%d), want len=16", got, len(got))
	}
	n, err = buf.Write([]byte("overflow"))
	if err != nil || n != 8 || buf.String() != "0123456789abcdef" {
		t.Fatalf("overflow write = (%d, %v) content=%q", n, err, buf.String())
	}
}

func TestVideoAnalysesCloseInterruptsInflightStartAndReleasesReservedTempBytes(t *testing.T) {
	startedOpen := make(chan struct{}, 1)
	v := NewVideoAnalyses(
		func(context.Context) (string, error) { return "/bin/true", nil },
		func(ctx context.Context, _, _ string) (io.ReadCloser, error) {
			select {
			case startedOpen <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return nil, ctx.Err()
		},
	)
	v.tempRoot = t.TempDir()
	v.maxInputBytes = 1024
	v.maxTempBytes = 4096

	errCh := make(chan error, 1)
	go func() {
		_, err := v.Start(context.Background(), "owner-close", nil, "https://example.com/v.mp4", nil)
		errCh <- err
	}()
	select {
	case <-startedOpen:
	case <-time.After(2 * time.Second):
		t.Fatal("Start did not enter open")
	}
	v.Close()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Start err after Close = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Start did not abort on Close")
	}
	v.mu.Lock()
	reserved := v.reservedTempBytes
	v.mu.Unlock()
	if reserved != 0 {
		t.Fatalf("reservedTempBytes = %d after aborted Start, want 0", reserved)
	}
}

func TestVideoAnalysesRehydrateSingleflightIsolatesFirstCallerCancel(t *testing.T) {
	prevDataDir := config.Cfg.DataDir
	tempDataDir := t.TempDir()
	t.Setenv("DATA_DIR", tempDataDir)
	config.Cfg.DataDir = tempDataDir
	t.Cleanup(func() { config.Cfg.DataDir = prevDataDir })

	mr := miniredis.RunT(t)
	redisClient := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	script := writeFakeCanvasVideoFFmpeg(t)
	openEntered := make(chan struct{}, 1)
	releaseOpen := make(chan struct{})
	v := NewVideoAnalyses(
		func(context.Context) (string, error) { return script, nil },
		func(ctx context.Context, _, _ string) (io.ReadCloser, error) {
			select {
			case openEntered <- struct{}{}:
			default:
			}
			select {
			case <-releaseOpen:
				return io.NopCloser(strings.NewReader("video-payload")), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	)
	v.SetRedisClient(redisClient)
	t.Cleanup(v.Close)

	sessionID := "sess-sf-iso"
	v.saveSessionToRedis(sessionID, &canvasVideoAnalysis{
		owner: "owner-sf", durationMs: 5000, sourceURL: "https://example.com/video.mp4",
		expiresAt: time.Now().UTC().Add(10 * time.Minute),
	})

	ctx1, cancel1 := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(2)
	var err1, err2 error
	var task1, task2 *canvasVideoAnalysis
	go func() {
		defer wg.Done()
		task1, err1 = v.rehydrateFromRedis(ctx1, "owner-sf", sessionID)
	}()
	select {
	case <-openEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("rehydrate did not enter open")
	}
	// 第二个并发调用方加入同一个 singleflight，随后取消第一个调用方。
	go func() {
		defer wg.Done()
		task2, err2 = v.rehydrateFromRedis(context.Background(), "owner-sf", sessionID)
	}()
	time.Sleep(30 * time.Millisecond)
	cancel1()
	time.Sleep(30 * time.Millisecond)
	close(releaseOpen)
	wg.Wait()

	if err1 != nil || task1 == nil {
		t.Fatalf("first caller failed: task=%v err=%v", task1, err1)
	}
	if err2 != nil || task2 == nil || task2.durationMs != 5000 {
		t.Fatalf("second caller must not be broken by first caller cancel: task=%v err=%v", task2, err2)
	}
	v.End("owner-sf", sessionID)
	v.mu.Lock()
	reserved := v.reservedTempBytes
	v.mu.Unlock()
	if reserved != 0 {
		t.Fatalf("reservedTempBytes = %d after End, want 0", reserved)
	}
}
