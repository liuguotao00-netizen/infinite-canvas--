package canvas

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// writeFakeCanvasVideoFFmpeg 生成可执行的伪 FFmpeg：
// probe 模式输出 5 秒时长；取帧模式按 trim 区间每 100ms 输出一帧（最多 trim=end_frame 帧）。
func writeFakeCanvasVideoFFmpeg(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-ffmpeg")
	script := `#!/bin/sh
mode="frames"
for arg in "$@"; do
  if [ "$arg" = "null" ]; then mode="probe"; fi
done
if [ "$mode" = "probe" ]; then
  printf '  Duration: 00:00:05.00, start: 0.000000, bitrate: 1 kb/s\n' >&2
  exit 0
fi
filter=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-vf" ]; then filter="$arg"; fi
  prev="$arg"
done
start=$(printf '%s' "$filter" | sed -n 's/.*trim=start=\([0-9][0-9]*\)ms:end=\([0-9][0-9]*\)ms.*/\1/p')
end=$(printf '%s' "$filter" | sed -n 's/.*trim=start=\([0-9][0-9]*\)ms:end=\([0-9][0-9]*\)ms.*/\2/p')
limit=$(printf '%s' "$filter" | sed -n 's/.*trim=end_frame=\([0-9][0-9]*\).*/\1/p')
if [ -z "$start" ] || [ -z "$end" ]; then
  printf 'invalid filter: %s\n' "$filter" >&2
  exit 1
fi
if [ -z "$limit" ]; then limit=1000; fi
t=$start
n=0
while [ "$t" -lt "$end" ] && [ "$n" -lt "$limit" ]; do
  pts=$((t * 1000))
  printf '%s\r\n' '--canvas_frame'
  printf '%s\r\n' 'Content-Type: image/jpeg'
  printf '%s\r\n' 'Content-Length: 4'
  printf '\r\n'
  printf '\377\330\377\331'
  printf '\r\n'
  printf 'n: %d pts: %d pts_time: 0.1\n' "$n" "$pts" >&2
  n=$((n + 1))
  t=$((t + 100))
done
printf '%s\r\n' '--canvas_frame--'
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func newFakeVideoAnalyses(t *testing.T) (*VideoAnalyses, string) {
	t.Helper()
	script := writeFakeCanvasVideoFFmpeg(t)
	v := NewVideoAnalyses(func(context.Context) (string, error) { return script, nil }, nil)
	t.Cleanup(v.Close)
	return v, script
}

func videoAnalysesDir(v *VideoAnalyses, id string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if task := v.entries[id]; task != nil {
		return task.dir
	}
	return ""
}

func videoAnalysesCounts(v *VideoAnalyses, owner string) (active int, ownerCount int, entries int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.active, v.owners[owner], len(v.entries)
}

func TestVideoAnalysisSessionLifecycleAndSegmentedFrames(t *testing.T) {
	v, _ := newFakeVideoAnalyses(t)
	ctx := context.Background()
	analysis, err := v.Start(ctx, "owner", strings.NewReader("video-bytes"), "", nil)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if analysis.ID == "" || analysis.DurationMs != 5000 {
		t.Fatalf("analysis=%+v", analysis)
	}
	dir := videoAnalysesDir(v, analysis.ID)
	if dir == "" {
		t.Fatal("missing session temp dir")
	}

	// 第一段：窗口 0..4000ms 由伪 FFmpeg 输出 25 帧，后端截取 24 帧并返回 nextMs 游标。
	first, err := v.Frames(ctx, "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 4000, Detailed: true})
	if err != nil {
		t.Fatalf("frames first: %v", err)
	}
	if len(first.Frames) != 24 || first.NextMs == nil || *first.NextMs != 2400 ||
		first.LastFrameUs == nil || *first.LastFrameUs != 2_300_000 {
		t.Fatalf("first batch frames=%d next=%v last=%v", len(first.Frames), first.NextMs, first.LastFrameUs)
	}
	if first.Frames[0].TimestampMs != 0 || first.Frames[1].TimestampMs != 100 || first.Frames[23].TimestampMs != 2300 ||
		len(first.Frames[0].JPEG) != 4 || first.Frames[0].Digest == "" {
		t.Fatalf("first frames content=%+v", first.Frames[:2])
	}

	// 第二段：从游标 2400ms 继续到 4000ms，得到剩余 16 帧且无后续游标。
	second, err := v.Frames(ctx, "owner", analysis.ID, CanvasVideoFrameWindow{
		StartMs: *first.NextMs, EndMs: 4000, Detailed: true, PreviousFrameUs: first.LastFrameUs,
	})
	if err != nil {
		t.Fatalf("frames second: %v", err)
	}
	if len(second.Frames) != 16 || second.NextMs != nil || second.Frames[0].TimestampMs != 2400 ||
		second.Frames[15].TimestampMs != 3900 || second.LastFrameUs == nil || *second.LastFrameUs != 3_900_000 {
		t.Fatalf("second batch=%+v", second)
	}

	// 非法区间统一返回可映射为 400 的哨兵错误。
	invalidWindows := []CanvasVideoFrameWindow{
		{StartMs: -1, EndMs: 1000},
		{StartMs: 1000, EndMs: 1000},
		{StartMs: 0, EndMs: 5001},
		{StartMs: 0, EndMs: 4001},
		{StartMs: 0, EndMs: 300, Original: true},
		{StartMs: 0, EndMs: 1000, PreviousFrameUs: func() *int64 { value := int64(-1); return &value }()},
	}
	for _, window := range invalidWindows {
		if _, err := v.Frames(ctx, "owner", analysis.ID, window); !errors.Is(err, ErrCanvasVideoInvalidWindow) {
			t.Errorf("window %+v err=%v want ErrCanvasVideoInvalidWindow", window, err)
		}
	}

	// 资源归属隔离：其他用户不能取帧或关闭，本人会话保持可用。
	if _, err := v.Frames(ctx, "other", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); !errors.Is(err, ErrCanvasVideoAnalysisNotFound) {
		t.Fatalf("foreign frames err=%v", err)
	}
	v.End("other", analysis.ID)
	if _, err := v.Frames(ctx, "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); err != nil {
		t.Fatalf("owner frames after foreign close: %v", err)
	}

	// 请求取消：取消本次取帧上下文不应破坏会话，后续仍可继续取帧。
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := v.Frames(cancelled, "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled frames err=%v", err)
	}
	if _, err := v.Frames(ctx, "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); err != nil {
		t.Fatalf("frames after request cancel: %v", err)
	}

	// 主动关闭：释放临时目录与配额，后续取帧返回不存在；重复关闭幂等。
	v.End("owner", analysis.ID)
	if _, err := v.Frames(ctx, "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000}); !errors.Is(err, ErrCanvasVideoAnalysisNotFound) {
		t.Fatalf("frames after close err=%v", err)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("temp dir not removed: %v", statErr)
	}
	active, ownerCount, entries := videoAnalysesCounts(v, "owner")
	if active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("after close active=%d owner=%d entries=%d", active, ownerCount, entries)
	}
	v.End("owner", analysis.ID)
}

func TestVideoAnalysisSessionTimeoutCleanup(t *testing.T) {
	v, _ := newFakeVideoAnalyses(t)
	v.timeout = 500 * time.Millisecond
	analysis, err := v.Start(context.Background(), "owner", strings.NewReader("video"), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := videoAnalysesDir(v, analysis.ID)
	if dir == "" {
		t.Fatal("missing temp dir")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		active, ownerCount, entries := videoAnalysesCounts(v, "owner")
		if active == 0 && ownerCount == 0 && entries == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	active, ownerCount, entries := videoAnalysesCounts(v, "owner")
	if active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("timeout did not release quota: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("timeout did not remove temp dir: %v", statErr)
	}
	if v.lookup("owner", analysis.ID) != nil {
		t.Fatal("timed out session still visible")
	}
	if !v.reserve("owner") {
		t.Fatal("quota not reserved after timeout")
	}
	v.release("owner")
}

func TestVideoAnalysisQuotaUploadLimitAndStartCleanup(t *testing.T) {
	v, script := newFakeVideoAnalyses(t)
	v.maxInputBytes = 16
	ctx := context.Background()
	ids := make([]string, 0, maxCanvasVideoAnalysesPerUser)
	for i := 0; i < maxCanvasVideoAnalysesPerUser; i++ {
		analysis, err := v.Start(ctx, "owner", strings.NewReader("video"), "", nil)
		if err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		ids = append(ids, analysis.ID)
	}
	if _, err := v.Start(ctx, "owner", strings.NewReader("video"), "", nil); !errors.Is(err, ErrCanvasVideoAnalysisBusy) {
		t.Fatalf("over user quota err=%v", err)
	}
	v.End("owner", ids[0])
	replacement, err := v.Start(ctx, "owner", strings.NewReader("video"), "", nil)
	if err != nil {
		t.Fatalf("start after release: %v", err)
	}
	for _, id := range ids[1:] {
		v.End("owner", id)
	}
	v.End("owner", replacement.ID)
	active, ownerCount, entries := videoAnalysesCounts(v, "owner")
	if active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("quota not released: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}

	// 超过上传大小限制：不进入 probe、释放配额且清理临时目录。
	if _, err := v.Start(ctx, "owner", strings.NewReader("0123456789abcdef!"), "", nil); !errors.Is(err, ErrCanvasVideoTooLarge) {
		t.Fatalf("too large err=%v", err)
	}
	if active, ownerCount, entries := videoAnalysesCounts(v, "owner"); active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("too large leaked reservation: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}

	// 多余 multipart 表单项 / 空文件 / 来源打不开同样释放配额。
	if _, err := v.Start(ctx, "owner", strings.NewReader("video"), "", func() error { return ErrCanvasVideoSourceForm }); !errors.Is(err, ErrCanvasVideoSourceForm) {
		t.Fatalf("verify end err=%v", err)
	}
	if _, err := v.Start(ctx, "owner", bytes.NewReader(nil), "", nil); err == nil {
		t.Fatal("empty upload should fail")
	}
	if active, ownerCount, entries := videoAnalysesCounts(v, "owner"); active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("failed starts leaked reservation: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}

	openFailed := NewVideoAnalyses(func(context.Context) (string, error) { return script, nil }, func(context.Context, string, string) (io.ReadCloser, error) {
		return nil, ErrCanvasVideoSourceUnavailable
	})
	if _, err := openFailed.Start(ctx, "owner", nil, "https://example.com/a.mp4", nil); !errors.Is(err, ErrCanvasVideoSourceUnavailable) {
		t.Fatalf("open error=%v", err)
	}
	if active, ownerCount, entries := videoAnalysesCounts(openFailed, "owner"); active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("open failure leaked reservation: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}

	// 准备阶段取消：返回 context.Canceled 并释放配额。
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	preparing := NewVideoAnalyses(func(prepareCtx context.Context) (string, error) {
		<-prepareCtx.Done()
		return "", prepareCtx.Err()
	}, nil)
	if _, err := preparing.Start(canceled, "owner", strings.NewReader("video"), "", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled prepare err=%v", err)
	}
	if active, ownerCount, entries := videoAnalysesCounts(preparing, "owner"); active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("canceled prepare leaked reservation: active=%d owner=%d entries=%d", active, ownerCount, entries)
	}
}

func TestVideoAnalysisConcurrentCloseAndFrames(t *testing.T) {
	v, _ := newFakeVideoAnalyses(t)
	analysis, err := v.Start(context.Background(), "owner", strings.NewReader("video"), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := videoAnalysesDir(v, analysis.ID)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			v.End("owner", analysis.ID)
		}()
		go func() {
			defer wg.Done()
			_, err := v.Frames(context.Background(), "owner", analysis.ID, CanvasVideoFrameWindow{StartMs: 0, EndMs: 1000})
			if err != nil && !errors.Is(err, ErrCanvasVideoAnalysisNotFound) &&
				!errors.Is(err, ErrCanvasVideoAnalysisBusy) && !errors.Is(err, context.Canceled) {
				t.Errorf("concurrent frames err=%v", err)
			}
		}()
	}
	wg.Wait()
	for i := 0; i < 4; i++ {
		v.End("owner", analysis.ID)
	}
	active, ownerCount, entries := videoAnalysesCounts(v, "owner")
	if active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("concurrent close counts active=%d owner=%d entries=%d", active, ownerCount, entries)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("concurrent close did not remove dir: %v", statErr)
	}
}

func TestVideoAnalysisCloseCancelsActiveSessions(t *testing.T) {
	v, _ := newFakeVideoAnalyses(t)
	analysis, err := v.Start(context.Background(), "owner", strings.NewReader("video"), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := videoAnalysesDir(v, analysis.ID)
	v.Close()
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("Close did not cleanup temp dir: %v", statErr)
	}
	if active, ownerCount, entries := videoAnalysesCounts(v, "owner"); active != 0 || ownerCount != 0 || entries != 0 {
		t.Fatalf("Close counts active=%d owner=%d entries=%d", active, ownerCount, entries)
	}
	if _, err := v.Start(context.Background(), "owner", strings.NewReader("video"), "", nil); !errors.Is(err, ErrCanvasVideoAnalysisBusy) {
		t.Fatalf("Start after Close err=%v", err)
	}
	v.Close()
}
