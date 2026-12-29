package canvas

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

const (
	MaxCanvasAnalysisVideoBytes = 100_000_000
	// DefaultMaxCanvasVideoTempBytes 限制 DATA_DIR/tmp/video-analysis 临时目录总磁盘占用硬上限（默认 1 GiB）。
	DefaultMaxCanvasVideoTempBytes = int64(1) << 30
	// 视频分析会占用磁盘与 FFmpeg 进程，按用户和全局分别设置并发上限，防止资源耗尽。
	maxCanvasVideoAnalysesPerUser = 4
	maxCanvasVideoAnalysesGlobal  = 64
	// 会话最长保留 20 分钟；到期由 taskCtx 的 AfterFunc 回收目录并释放配额。
	canvasVideoAnalysisDefaultTimeout = 20 * time.Minute
	// maxCanvasFFmpegStderrBytes 限制单次 FFmpeg 进程 stderr 缓冲上限（256 KiB），避免异常视频输出撑爆内存。
	maxCanvasFFmpegStderrBytes = 256 << 10
	// canvasVideoExtractTimeout 限制单次 FFmpeg 取帧命令最长执行时间，防止异常码流拖死工作协程。
	canvasVideoExtractTimeout = 45 * time.Second
)

// cappedBuffer 将写入字节数限制在 max 上限内；超限后静默丢弃尾部但仍返回完整写入长度，
// 避免 FFmpeg 写 stderr 时收到短写错误。
type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	total := len(p)
	if c.max <= 0 || c.buf.Len() >= c.max {
		return total, nil
	}
	remain := c.max - c.buf.Len()
	if len(p) > remain {
		p = p[:remain]
	}
	_, _ = c.buf.Write(p)
	return total, nil
}

func (c *cappedBuffer) String() string {
	return c.buf.String()
}

var (
	ErrCanvasVideoInvalidSource     = errors.New("仅支持有效的 HTTP(S) 视频地址")
	ErrCanvasVideoSourceUnavailable = errors.New("Go 无法直接读取该视频来源")
	ErrCanvasVideoAnalysisNotFound  = errors.New("视频分析已结束或不存在")
	ErrCanvasVideoAnalysisBusy      = errors.New("该视频分析任务正在取帧，请稍后再试")
	ErrCanvasVideoTempBudgetFull    = errors.New("视频分析临时存储配额已满，请稍后再试")
	ErrCanvasVideoTooLarge          = errors.New("视频文件超过 100 MB")
	ErrCanvasVideoSourceForm        = errors.New("每次分析只提交一个视频来源")
	ErrCanvasVideoInvalidWindow     = errors.New("无效的视频取帧区间")
	ErrCanvasVideoNoDecoder         = errors.New("服务端未能准备视频分析所需的精简 FFmpeg")
)

// SizedReader 表示可提前声明内容字节长度的视频输入流（如 HTTP Content-Length 或对象存储元数据大小）。
type SizedReader interface {
	ContentLength() int64
}

// VideoAnalyses 的配额包含正在准备的任务。关停后禁止新增，等待取帧与清理结束。
// 临时目录统一收口至 DATA_DIR/tmp/video-analysis，并在接入 Redis 后支持跨实例会话元数据同步与按需恢复。
type VideoAnalyses struct {
	mu                sync.Mutex
	entries           map[string]*canvasVideoAnalysis
	owners            map[string]int
	active            int
	closed            bool
	reservedTempBytes int64
	shutdownCtx       context.Context
	shutdownCancel    context.CancelFunc
	wg                sync.WaitGroup
	prepare           func(context.Context) (string, error)
	open              func(context.Context, string, string) (io.ReadCloser, error)
	timeout           time.Duration
	maxInputBytes     int64
	tempRoot          string
	maxTempBytes      int64
	orphanMaxAge      time.Duration

	redisMu    sync.RWMutex
	redis      *goredis.Client
	instanceID string
	rehydrate  singleflight.Group
}

func NewVideoAnalyses(prepare func(context.Context) (string, error), open func(context.Context, string, string) (io.ReadCloser, error)) *VideoAnalyses {
	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())
	v := &VideoAnalyses{
		entries:        make(map[string]*canvasVideoAnalysis),
		owners:         make(map[string]int),
		shutdownCtx:    shutdownCtx,
		shutdownCancel: shutdownCancel,
		prepare:        prepare,
		open:           open,
		timeout:        canvasVideoAnalysisDefaultTimeout,
		maxInputBytes:  MaxCanvasAnalysisVideoBytes,
		maxTempBytes:   DefaultMaxCanvasVideoTempBytes,
		orphanMaxAge:   canvasVideoAnalysisDefaultTimeout,
		instanceID:     config.InstanceID(),
	}
	v.CleanupOrphanDirs(v.orphanMaxAge)
	return v
}
func (v *VideoAnalyses) reserve(owner string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed || v.active >= maxCanvasVideoAnalysesGlobal || v.owners[owner] >= maxCanvasVideoAnalysesPerUser {
		return false
	}
	v.active++
	v.owners[owner]++
	v.wg.Add(1)
	return true
}
func (v *VideoAnalyses) release(owner string) {
	v.mu.Lock()
	v.active--
	v.owners[owner]--
	if v.owners[owner] == 0 {
		delete(v.owners, owner)
	}
	v.mu.Unlock()
	v.wg.Done()
}
func (v *VideoAnalyses) Close() {
	v.mu.Lock()
	v.closed = true
	cancelRoot := v.shutdownCancel
	for _, task := range v.entries {
		task.cancel()
	}
	v.mu.Unlock()
	// 先取消根 shutdownCtx，立即打断在途 Start()/rehydrate 的下载与探测，再等待所有协程退出。
	if cancelRoot != nil {
		cancelRoot()
	}
	v.wg.Wait()
}

type CanvasVideoAnalysis struct {
	ID         string `json:"id"`
	DurationMs int64  `json:"durationMs"`
}

type canvasVideoAnalysis struct {
	owner         string
	dir           string
	input         string
	ffmpeg        string
	sourceURL     string
	durationMs    int64
	sizeBytes     int64
	reservedBytes int64
	createdAt     time.Time
	expiresAt     time.Time
	ctx           context.Context
	cancel        context.CancelFunc
	mu            sync.Mutex
}

func (v *VideoAnalyses) Start(
	ctx context.Context, owner string, upload io.Reader, videoURL string, verifyUploadEnd func() error,
) (CanvasVideoAnalysis, error) {
	if owner == "" {
		return CanvasVideoAnalysis{}, ErrCanvasVideoAnalysisNotFound
	}
	if !v.reserve(owner) {
		return CanvasVideoAnalysis{}, ErrCanvasVideoAnalysisBusy
	}
	published := false
	defer func() {
		if !published {
			v.release(owner)
		}
	}()
	startCtx, cancelStart := context.WithCancel(kernel.EnsureContext(ctx))
	defer cancelStart()
	stopShutdown := context.AfterFunc(v.rootShutdownCtx(), cancelStart)
	defer stopShutdown()

	ffmpeg, err := v.prepare(startCtx)
	if err != nil {
		if startCtx.Err() != nil {
			return CanvasVideoAnalysis{}, startCtx.Err()
		}
		return CanvasVideoAnalysis{}, fmt.Errorf("%w: %v", ErrCanvasVideoNoDecoder, err)
	}

	trimmedURL := strings.TrimSpace(videoURL)
	if upload == nil {
		source, err := v.open(startCtx, owner, trimmedURL)
		if err != nil {
			return CanvasVideoAnalysis{}, err
		}
		defer source.Close()
		stop := context.AfterFunc(startCtx, func() { _ = source.Close() })
		defer stop()
		upload = source
	}

	knownBytes := knownVideoContentLength(upload)
	if knownBytes > v.effectiveMaxInputBytes() {
		return CanvasVideoAnalysis{}, ErrCanvasVideoTooLarge
	}
	reservedBytes, err := v.reserveTempBudget(knownBytes)
	if err != nil {
		return CanvasVideoAnalysis{}, err
	}
	defer func() {
		if !published {
			v.releaseTempBudget(reservedBytes)
		}
	}()

	dir, err := v.createSessionTempDir()
	if err != nil {
		return CanvasVideoAnalysis{}, errors.New("无法创建视频分析临时目录")
	}

	defer func() {
		if !published {
			_ = os.RemoveAll(dir)
		}
	}()

	input := filepath.Join(dir, "input.media")
	writtenBytes, err := v.writeVideoTempInput(startCtx, input, upload, trimmedURL)
	if err != nil {
		return CanvasVideoAnalysis{}, err
	}
	if verifyUploadEnd != nil {
		if err := verifyUploadEnd(); err != nil {
			return CanvasVideoAnalysis{}, err
		}
	}
	// 落盘后按实际写入字节修正临时目录配额预占账本，并复核磁盘总占用。
	reservedBytes, err = v.adjustTempBudget(reservedBytes, writtenBytes)
	if err != nil {
		return CanvasVideoAnalysis{}, err
	}
	if err := v.ensureTempBudget(0); err != nil {
		return CanvasVideoAnalysis{}, err
	}

	timeout := v.sessionTimeout()
	// 探测阶段使用独立的准备上限，不占用会话 TTL；会话 TTL 从会话创建完成后开始计算。
	probeCtx, cancelProbe := context.WithDeadline(startCtx, time.Now().Add(canvasVideoAnalysisDefaultTimeout))
	durationMs, err := readCanvasVideoDuration(probeCtx, ffmpeg, input)
	cancelProbe()
	if err != nil {
		return CanvasVideoAnalysis{}, err
	}
	if err := startCtx.Err(); err != nil {
		return CanvasVideoAnalysis{}, err
	}

	now := time.Now().UTC()
	expiresAt := now.Add(timeout)
	taskCtx, cancel := kernel.BoundedContextDeadline(expiresAt)
	if err := taskCtx.Err(); err != nil {
		cancel()
		return CanvasVideoAnalysis{}, err
	}
	id := uuid.NewString()
	task := &canvasVideoAnalysis{
		owner: owner, dir: dir, input: input, ffmpeg: ffmpeg, sourceURL: trimmedURL,
		durationMs: durationMs, sizeBytes: writtenBytes, reservedBytes: reservedBytes,
		createdAt: now, expiresAt: expiresAt, ctx: taskCtx, cancel: cancel,
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		cancel()
		return CanvasVideoAnalysis{}, context.Canceled
	}
	v.entries[id] = task
	v.mu.Unlock()
	published = true
	v.saveSessionToRedis(id, task)
	context.AfterFunc(taskCtx, func() { v.remove(id, task) })
	return CanvasVideoAnalysis{ID: id, DurationMs: durationMs}, nil
}

func (v *VideoAnalyses) lookup(owner, id string) *canvasVideoAnalysis {
	v.mu.Lock()
	defer v.mu.Unlock()
	task := v.entries[id]
	if task == nil || task.owner != owner || task.ctx.Err() != nil {
		return nil
	}
	return task
}
func (v *VideoAnalyses) End(owner, id string) {
	if task := v.lookup(owner, id); task != nil {
		v.remove(id, task)
		v.deleteSessionFromRedis(owner, id, true)
		return
	}
	v.deleteSessionFromRedis(owner, id, false)
}
func (v *VideoAnalyses) remove(id string, task *canvasVideoAnalysis) {
	v.mu.Lock()
	if v.entries[id] != task {
		v.mu.Unlock()
		return
	}
	delete(v.entries, id)
	v.releaseTempBudgetLocked(task.reservedBytes)
	v.mu.Unlock()
	task.cancel()
	task.mu.Lock()
	_ = os.RemoveAll(task.dir)
	task.mu.Unlock()
	v.release(task.owner)
}

var canvasVideoDuration = regexp.MustCompile(`(?m)^  Duration: (\d+):(\d{2}):(\d{2}\.\d{2}),`)

func readCanvasVideoDuration(ctx context.Context, ffmpeg, input string) (int64, error) {
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-nostdin", "-loglevel", "info", "-xerror", "-nostats",
		"-protocol_whitelist", "file", "-format_whitelist", "mov,matroska,webm", "-i", input,
		"-map", "0:V:0", "-an", "-sn", "-dn", "-c:v", "copy", "-frames:v", "0",
		"-f", "null", "-",
	)
	logs := &cappedBuffer{max: maxCanvasFFmpegStderrBytes}
	cmd.Stderr = logs
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if errors.Is(err, os.ErrNotExist) {
			return 0, ErrCanvasVideoNoDecoder
		}
		return 0, errors.New("无法读取视频轨或当前视频编码不受支持")
	}

	match := canvasVideoDuration.FindStringSubmatch(logs.String())
	if match == nil {
		return 0, errors.New("无法读取视频时长")
	}
	duration, err := time.ParseDuration(match[1] + "h" + match[2] + "m" + match[3] + "s")
	if err != nil {
		return 0, errors.New("视频时长无效")
	}
	return duration.Milliseconds(), nil
}

type CanvasVideoFrameWindow struct {
	StartMs         int64  `json:"startMs"`
	EndMs           int64  `json:"endMs"`
	Original        bool   `json:"original"`
	Detailed        bool   `json:"detailed"`
	PreviousFrameUs *int64 `json:"previousFrameUs"`
}

type CanvasVideoAnalysisFrame struct {
	TimestampMs int64  `json:"timestampMs"`
	JPEG        []byte `json:"jpeg"`
	Digest      string `json:"digest"`
}

type CanvasVideoAnalysisBatch struct {
	Frames      []CanvasVideoAnalysisFrame `json:"frames"`
	NextMs      *int64                     `json:"nextMs"`
	LastFrameUs *int64                     `json:"lastFrameUs"`
}

func (v *VideoAnalyses) Frames(
	ctx context.Context, owner, id string, window CanvasVideoFrameWindow,
) (CanvasVideoAnalysisBatch, error) {
	task := v.lookup(owner, id)
	if task == nil {
		var err error
		task, err = v.rehydrateFromRedis(ctx, owner, id)
		if err != nil {
			return CanvasVideoAnalysisBatch{}, err
		}
		if task == nil {
			return CanvasVideoAnalysisBatch{}, ErrCanvasVideoAnalysisNotFound
		}
	}
	if window.StartMs < 0 || window.EndMs <= window.StartMs ||
		window.EndMs > task.durationMs || window.EndMs-window.StartMs > 4000 ||
		(window.Original && window.EndMs-window.StartMs > 250) ||
		(window.PreviousFrameUs != nil && *window.PreviousFrameUs < 0) {
		return CanvasVideoAnalysisBatch{}, ErrCanvasVideoInvalidWindow
	}
	if !task.mu.TryLock() {
		return CanvasVideoAnalysisBatch{}, ErrCanvasVideoAnalysisBusy
	}
	defer task.mu.Unlock()
	if task.ctx.Err() != nil {
		return CanvasVideoAnalysisBatch{}, ErrCanvasVideoAnalysisNotFound
	}
	return task.extractFrames(ctx, window)
}

var canvasVideoFramePTS = regexp.MustCompile(`\bn:\s*\d+\s+pts:\s*(-?\d+)\s+pts_time:`)

func (task *canvasVideoAnalysis) extractFrames(
	ctx context.Context, window CanvasVideoFrameWindow,
) (CanvasVideoAnalysisBatch, error) {
	const maxFrames = 24
	const maxFrameBytes = 512 << 10
	const maxBatchBytes = 12 << 20
	spacingUs := 1_000_000
	if window.Detailed {
		spacingUs = 500_000
	}
	// 短区间改用 0.1 秒原帧间隔，避免 250ms 区间只取到一帧而丢掉区间内的画面变化。
	if window.Original {
		spacingUs = 100_000
	}
	first := "1"
	if window.PreviousFrameUs != nil {
		first = fmt.Sprintf("gte(pts-%d,%d)", *window.PreviousFrameUs, spacingUs)
	}
	pick := fmt.Sprintf("if(isnan(prev_selected_pts),%s,gte(pts-prev_selected_pts,%d))", first, spacingUs)
	if !window.Original {
		pick = fmt.Sprintf(
			"if(isnan(prev_selected_pts),1,gt(floor((pts-%[1]d)/%[2]d),floor((prev_selected_pts-%[1]d)/%[2]d)))",
			window.StartMs*1_000, spacingUs,
		)
	}
	start := strconv.FormatInt(window.StartMs, 10) + "ms"
	end := strconv.FormatInt(window.EndMs, 10) + "ms"
	// Match the requested millisecond boundaries on FFmpeg's microsecond time base.
	filter := fmt.Sprintf(
		"settb=AVTB,trim=start=%s:end=%s,select='%s',trim=end_frame=%d,scale=640:640:force_original_aspect_ratio=decrease:force_divisible_by=2,format=yuvj420p,showinfo=checksum=0",
		start, end, pick, maxFrames+1,
	)

	ctx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), canvasVideoExtractTimeout)
	defer cancel()
	stop := context.AfterFunc(task.ctx, cancel)
	defer stop()
	cmd := exec.CommandContext(ctx, task.ffmpeg,
		"-hide_banner", "-nostdin", "-loglevel", "info", "-xerror", "-nostats",
		"-copyts", "-start_at_zero", "-protocol_whitelist", "file",
		"-format_whitelist", "mov,matroska,webm", "-threads", "2",
		"-ss", start, "-i", task.input,
		"-map", "0:V:0", "-an", "-sn", "-dn", "-filter_threads", "1",
		"-vf", filter, "-fps_mode", "passthrough",
		"-c:v", "mjpeg", "-threads", "2", "-q:v", "5",
		"-f", "mpjpeg", "-boundary_tag", "canvas_frame", "pipe:1",
	)

	logs := &cappedBuffer{max: maxCanvasFFmpegStderrBytes}
	cmd.Stderr = logs
	output, err := cmd.StdoutPipe()
	if err != nil {
		return CanvasVideoAnalysisBatch{}, err
	}
	if err = cmd.Start(); err != nil {
		_ = output.Close()
		return CanvasVideoAnalysisBatch{}, err
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = output.Close()
			_ = cmd.Wait()
		}
	}()

	reader := multipart.NewReader(output, "canvas_frame")
	frames := make([]CanvasVideoAnalysisFrame, 0, maxFrames+1)
	totalBytes := 0
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return CanvasVideoAnalysisBatch{}, errors.New("FFmpeg 图片输出异常")
		}
		jpeg, err := io.ReadAll(io.LimitReader(part, maxFrameBytes+1))
		if err != nil {
			return CanvasVideoAnalysisBatch{}, err
		}
		totalBytes += len(jpeg)
		if len(jpeg) < 4 || len(jpeg) > maxFrameBytes ||
			totalBytes > maxBatchBytes || len(frames) > maxFrames {
			return CanvasVideoAnalysisBatch{}, errors.New("视频帧超过单批输出限制")
		}
		frames = append(frames, CanvasVideoAnalysisFrame{
			JPEG:   jpeg,
			Digest: fmt.Sprintf("%x", sha256.Sum256(jpeg)),
		})
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		if ctx.Err() != nil {
			return CanvasVideoAnalysisBatch{}, ctx.Err()
		}
		return CanvasVideoAnalysisBatch{}, errors.New("FFmpeg 取帧失败")
	}

	timestamps := canvasVideoFramePTS.FindAllStringSubmatch(logs.String(), -1)
	if len(timestamps) != len(frames) {
		return CanvasVideoAnalysisBatch{}, errors.New("视频帧与时间戳数量不匹配")
	}
	batch := CanvasVideoAnalysisBatch{Frames: frames}
	for index, match := range timestamps {
		pts, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || pts < 0 {
			return CanvasVideoAnalysisBatch{}, errors.New("视频帧时间戳无效")
		}
		frames[index].TimestampMs = pts / 1_000
		if index == min(len(frames), maxFrames)-1 {
			batch.LastFrameUs = &pts
		}
	}

	if len(frames) > maxFrames {
		nextMs := frames[maxFrames].TimestampMs
		if nextMs <= window.StartMs || nextMs >= window.EndMs {
			return CanvasVideoAnalysisBatch{}, errors.New("视频帧需要更小的取帧区间")
		}
		batch.Frames = frames[:maxFrames]
		batch.NextMs = &nextMs
	}
	return batch, nil
}
