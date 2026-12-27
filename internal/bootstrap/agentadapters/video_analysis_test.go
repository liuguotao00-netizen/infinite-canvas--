package agentadapters

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	canvas "mfncanvas/internal/modules/canvas"
	"mfncanvas/internal/platform/kernel"
)

func writeFakeAdapterFFmpeg(t *testing.T) string {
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

func TestVideoAnalysisAdapterResolvesStorageKeyAndReleasesSession(t *testing.T) {
	script := writeFakeAdapterFFmpeg(t)
	var mu sync.Mutex
	opened := []string{}
	videos := canvas.NewVideoAnalyses(
		func(context.Context) (string, error) { return script, nil },
		func(_ context.Context, _ string, raw string) (io.ReadCloser, error) {
			mu.Lock()
			opened = append(opened, raw)
			mu.Unlock()
			return io.NopCloser(strings.NewReader("video-bytes")), nil
		},
	)
	t.Cleanup(videos.Close)
	adapter := VideoAnalysisAdapter{Videos: videos}
	ctx := context.Background()

	session, err := adapter.Start(ctx, "owner", agentdto.VideoAnalysisSource{StorageKey: "resource:res-9"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if session.ID == "" || session.DurationMs != 5000 {
		t.Fatalf("session=%+v", session)
	}
	mu.Lock()
	if len(opened) != 1 || opened[0] != "/api/resources/res-9/file" {
		t.Fatalf("仅 storageKey 来源未解析为站内资源地址: %v", opened)
	}
	mu.Unlock()
	batch, err := adapter.Frames(ctx, "owner", session.ID, agentdto.VideoFrameWindow{StartMs: 0, EndMs: 1000})
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	if len(batch.Frames) != 10 || batch.Frames[0].TimestampMs != 0 || batch.Frames[0].Digest == "" || len(batch.Frames[0].JPEG) != 4 {
		t.Fatalf("unexpected frames batch=%+v", batch)
	}
	adapter.End("owner", session.ID)
	if _, err := adapter.Frames(ctx, "owner", session.ID, agentdto.VideoFrameWindow{StartMs: 0, EndMs: 1000}); err == nil {
		t.Fatal("closed session must reject frames")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 404 {
			t.Fatalf("closed session error=%v", err)
		}
	}

	if _, err := adapter.Start(ctx, "owner", agentdto.VideoAnalysisSource{URL: "blob:temporary-preview"}); err == nil {
		t.Fatal("temporary blob source must be rejected")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasVideoSourceUnavailable {
			t.Fatalf("invalid source error=%v", err)
		}
	}
	closedCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := adapter.Start(closedCtx, "owner", agentdto.VideoAnalysisSource{StorageKey: "resource:res-9"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled start must propagate context cancellation: %v", err)
	}
}
