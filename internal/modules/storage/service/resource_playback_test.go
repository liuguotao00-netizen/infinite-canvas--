package service

import (
	"context"
	"encoding/binary"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
)

func TestCodecFromMoovDetectsHEVC(t *testing.T) {
	stsd := make([]byte, 16)
	copy(stsd[12:16], "hvc1")
	moov := box("trak", box("mdia", box("minf", box("stbl", box("stsd", stsd)))))
	if got := codecFromMoov(moov); got != VideoCodecH265 {
		t.Fatalf("codec = %q, want %s", got, VideoCodecH265)
	}
}

// sparseMP4ReaderAt 模拟超大 MP4 文件（例如 512MB mdat + 末尾大 moov），统计实际读取字节数，
// 验证 ProbeVideoCodecFromReaderAt 仅做 O(1) 盒头跳步读取而绝不整包加载 moov。
type sparseMP4ReaderAt struct {
	size      int64
	segments  []sparseSegment
	bytesRead atomic.Int64
}

type sparseSegment struct {
	offset int64
	data   []byte
}

func (s *sparseMP4ReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= s.size {
		return 0, os.ErrInvalid
	}
	n := len(p)
	if off+int64(n) > s.size {
		n = int(s.size - off)
	}
	for i := 0; i < n; i++ {
		p[i] = 0
	}
	for _, seg := range s.segments {
		segStart := seg.offset
		segEnd := seg.offset + int64(len(seg.data))
		readStart := off
		readEnd := off + int64(n)
		if readEnd <= segStart || readStart >= segEnd {
			continue
		}
		lo := max(readStart, segStart)
		hi := min(readEnd, segEnd)
		copy(p[lo-readStart:hi-readStart], seg.data[lo-segStart:hi-segStart])
	}
	s.bytesRead.Add(int64(n))
	return n, nil
}

func makeBoxHeader(typ string, size int64) []byte {
	if size > int64(^uint32(0)) {
		hdr := make([]byte, 16)
		binary.BigEndian.PutUint32(hdr[:4], 1)
		copy(hdr[4:8], typ)
		binary.BigEndian.PutUint64(hdr[8:16], uint64(size))
		return hdr
	}
	hdr := make([]byte, 8)
	binary.BigEndian.PutUint32(hdr[:4], uint32(size))
	copy(hdr[4:8], typ)
	return hdr
}

func TestMoovStreamProbeLargeMP4WithoutLoadingMoov(t *testing.T) {
	// 构造虚拟 5GB+ 文件布局：ftyp(24B) + 64-bit mdat(5GB) + moov(32MB: 含 31MB 模拟采样表 + 音轨 + H.265 视轨)。
	ftypSize := int64(24)
	mdatSize := int64(5 << 30) // > 4GB，触发 64-bit extended size box
	audioStsd := make([]byte, 16)
	copy(audioStsd[12:16], "mp4a")
	audioTrak := box("trak", box("mdia", box("minf", box("stbl", box("stsd", audioStsd)))))

	hugeStszSize := int64(31 << 20) // 31MB 样本表，流式探测应整块跳过而不读取其正文
	videoStsd := make([]byte, 16)
	copy(videoStsd[12:16], "hvc1")
	videoStsdBox := box("stsd", videoStsd)
	videoStblSize := int64(8) + hugeStszSize + int64(len(videoStsdBox))
	videoMinfSize := int64(8) + videoStblSize
	videoMdiaSize := int64(8) + videoMinfSize
	videoTrakSize := int64(8) + videoMdiaSize
	moovSize := int64(8) + int64(len(audioTrak)) + videoTrakSize

	moovOff := ftypSize + mdatSize
	audioOff := moovOff + 8
	videoTrakOff := audioOff + int64(len(audioTrak))
	videoMdiaOff := videoTrakOff + 8
	videoMinfOff := videoMdiaOff + 8
	videoStblOff := videoMinfOff + 8
	hugeStszOff := videoStblOff + 8
	videoStsdOff := hugeStszOff + hugeStszSize

	reader := &sparseMP4ReaderAt{
		size: moovOff + moovSize,
		segments: []sparseSegment{
			{offset: 0, data: makeBoxHeader("ftyp", ftypSize)},
			{offset: ftypSize, data: makeBoxHeader("mdat", mdatSize)},
			{offset: moovOff, data: makeBoxHeader("moov", moovSize)},
			{offset: audioOff, data: audioTrak},
			{offset: videoTrakOff, data: makeBoxHeader("trak", videoTrakSize)},
			{offset: videoMdiaOff, data: makeBoxHeader("mdia", videoMdiaSize)},
			{offset: videoMinfOff, data: makeBoxHeader("minf", videoMinfSize)},
			{offset: videoStblOff, data: makeBoxHeader("stbl", videoStblSize)},
			{offset: hugeStszOff, data: makeBoxHeader("stsz", hugeStszSize)},
			{offset: videoStsdOff, data: videoStsdBox},
		},
	}

	got := ProbeVideoCodecFromReaderAt(reader, reader.size)
	if got != VideoCodecH265 {
		t.Fatalf("codec = %q, want %s", got, VideoCodecH265)
	}
	if read := reader.bytesRead.Load(); read > 1024 {
		t.Fatalf("expected O(1) header reads (<1KB), actually read %d bytes", read)
	}

	// 验证真实本地文件 ProbeVideoCodec（包含 size==0 延伸至文件尾的 moov 盒）。
	stsdH264 := make([]byte, 16)
	copy(stsdH264[12:16], "avc1")
	innerMoov := box("trak", box("mdia", box("minf", box("stbl", box("stsd", stsdH264)))))
	moovZeroHdr := make([]byte, 8)
	copy(moovZeroHdr[4:8], "moov") // size == 0 表示直至 EOF
	mp4File := filepath.Join(t.TempDir(), "eof-moov.mp4")
	content := append(append(box("ftyp", []byte("isom")), moovZeroHdr...), innerMoov...)
	if err := os.WriteFile(mp4File, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if gotFile := ProbeVideoCodec(mp4File); gotFile != videoCodecH264 {
		t.Fatalf("ProbeVideoCodec(size=0 moov) = %q, want %s", gotFile, videoCodecH264)
	}

	// 验证畸形 MP4（非法短尺寸）安全返回空串不 panic、不死循环。
	malformed := []byte{0, 0, 0, 3, 'm', 'o', 'o', 'v', 0, 0, 0, 0}
	if gotBad := codecFromMoov(malformed); gotBad != "" {
		t.Fatalf("expected empty codec for malformed mp4, got %q", gotBad)
	}
}

func box(typ string, payload []byte) []byte {
	buf := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(buf)))
	copy(buf[4:8], typ)
	copy(buf[8:], payload)
	return buf
}

func TestRunH264TranscodeWhitelistTimeoutAndConcurrency(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake ffmpeg requires unix")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "ffmpeg-args.txt")
	fakeFFmpeg := filepath.Join(dir, "fake-ffmpeg.sh")
	script := `#!/bin/sh
echo "$@" > "` + argsFile + `"
if [ "$FAKE_SLEEP" != "" ]; then
  sleep "$FAKE_SLEEP"
fi
for last in "$@"; do :; done
printf "fake-h264" > "$last"
`
	if err := os.WriteFile(fakeFFmpeg, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 正常执行：校验 -protocol_whitelist file,pipe 位于 -i 之前，且产物落盘。
	dst := filepath.Join(dir, "out.mp4")
	sem := make(chan struct{}, 2)
	if err := runH264TranscodeWithLimiter(context.Background(), sem, 5*time.Second, fakeFFmpeg, "/tmp/src.mp4", dst); err != nil {
		t.Fatalf("runH264TranscodeWithLimiter failed: %v", err)
	}
	rawArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	argsText := string(rawArgs)
	wlIdx := strings.Index(argsText, "-protocol_whitelist file,pipe")
	inIdx := strings.Index(argsText, "-i /tmp/src.mp4")
	if wlIdx < 0 || inIdx < 0 || wlIdx > inIdx {
		t.Fatalf("ffmpeg args missing protocol whitelist before -i: %q", argsText)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "fake-h264" {
		t.Fatalf("transcoded output=%q err=%v", data, err)
	}

	// 2. 超时终止：超时必须中断子进程并返回超时错误。
	t.Setenv("FAKE_SLEEP", "5")
	timeoutDst := filepath.Join(dir, "timeout.mp4")
	err = runH264TranscodeWithLimiter(context.Background(), sem, 150*time.Millisecond, fakeFFmpeg, "/tmp/src.mp4", timeoutDst)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if _, statErr := os.Stat(timeoutDst); !os.IsNotExist(statErr) {
		t.Fatalf("timed-out transcode must not leave output file, err=%v", statErr)
	}

	// 3. 并发上限：信号量容量为 2 时，4 个并发任务同时进入转码的峰值不超过 2。
	t.Setenv("FAKE_SLEEP", "")
	activeFile := filepath.Join(dir, "concurrency.sh")
	if err := os.WriteFile(activeFile, []byte("#!/bin/sh\nsleep 0.15\nfor last in \"$@\"; do :; done\nprintf ok > \"$last\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	limitSem := make(chan struct{}, 2)
	var peak atomic.Int32
	stopMonitor := make(chan struct{})
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		for {
			n := int32(len(limitSem))
			for {
				old := peak.Load()
				if n <= old || peak.CompareAndSwap(old, n) {
					break
				}
			}
			select {
			case <-time.After(10 * time.Millisecond):
			case <-stopMonitor:
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		outPath := filepath.Join(dir, "c"+string(rune('0'+i))+".mp4")
		go func(out string) {
			defer wg.Done()
			if err := runH264TranscodeWithLimiter(context.Background(), limitSem, 5*time.Second, activeFile, "/tmp/src.mp4", out); err != nil {
				t.Errorf("concurrent transcode failed: %v", err)
			}
		}(outPath)
	}
	wg.Wait()
	close(stopMonitor)
	<-monitorDone
	if peak.Load() > 2 {
		t.Fatalf("concurrency exceeded semaphore cap 2: peak=%d", peak.Load())
	}
}

func TestRecoverStuckPlaybackTranscodes(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := storagerepository.NewStore(store)
	now := time.Now().UTC()
	stuck := &storagedto.Resource{
		ID: "res-stuck-1", UserID: "u1", Provider: "local", ObjectKey: "local/stuck.mp4",
		Kind: "video", MimeType: "video/mp4", Size: 100, Status: storagedto.ResourceStatusReady,
		PlaybackStatus: storagedto.PlaybackStatusProcessing, CreatedAt: now, UpdatedAt: now,
	}
	ready := &storagedto.Resource{
		ID: "res-ready-1", UserID: "u1", Provider: "local", ObjectKey: "local/ready.mp4",
		Kind: "video", MimeType: "video/mp4", Size: 100, Status: storagedto.ResourceStatusReady,
		PlaybackStatus: storagedto.PlaybackStatusReady, PlaybackObjectKey: "res-ready-1.mp4",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateResource(stuck); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateResource(ready); err != nil {
		t.Fatal(err)
	}

	recovered, err := RecoverStuckPlaybackTranscodes(store)
	if err != nil || recovered != 1 {
		t.Fatalf("recovered=%d err=%v, want 1", recovered, err)
	}
	afterStuck, err := repo.GetResource(stuck.ID)
	if err != nil || afterStuck.PlaybackStatus != storagedto.PlaybackStatusNone || afterStuck.PlaybackObjectKey != "" {
		t.Fatalf("stuck resource after recovery = %+v err=%v", afterStuck, err)
	}
	afterReady, err := repo.GetResource(ready.ID)
	if err != nil || afterReady.PlaybackStatus != storagedto.PlaybackStatusReady || afterReady.PlaybackObjectKey != "res-ready-1.mp4" {
		t.Fatalf("ready resource must stay untouched = %+v err=%v", afterReady, err)
	}
}
