package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	gorm "gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/storage"
)

// ErrPlaybackNotReady 表示资源没有可用的浏览器兼容播放副本，file 端点应回退原件。
var ErrPlaybackNotReady = errors.New("播放副本尚未就绪")

const (
	playbackDirName                     = "playback"
	videoCodecH264                      = "h264"
	VideoCodecH265                      = "h265"
	videoCodecAV1                       = "av1"
	videoCodecVP9                       = "vp9"
	VideoCodecMPEG4                     = "mpeg4"
	probeMaxBoxDepth                    = 16
	probeMaxVisitedBoxes                = 10000
	playbackPersistMax                  = 3
	defaultPlaybackTranscodeTimeout     = 10 * time.Minute
	defaultPlaybackTranscodeConcurrency = 2
)

// playbackTranscodeSem 限制本进程内并发 H.264 转码任务数（默认 2），防止视频转码耗尽 CPU 与磁盘 IO。
// archtest:immutable 进程级固定容量的有界并发信号量，无可变缓存语义。
var playbackTranscodeSem = make(chan struct{}, defaultPlaybackTranscodeConcurrency)

// RecoverStuckPlaybackTranscodes 供服务启动或后台 worker 启动时恢复崩溃残留的 playback_status='processing' 记录。
func RecoverStuckPlaybackTranscodes(store *gorm.DB) (int64, error) {
	if store == nil {
		return 0, errors.New("数据库连接未初始化")
	}
	recovered, err := storagerepository.NewStore(store).ResetStuckResourcePlaybackTranscodes()
	if err != nil {
		slog.Warn(fmt.Sprintf("recover stuck playback transcodes failed: error=%v", err))
		return 0, err
	}
	if recovered > 0 {
		slog.Info(fmt.Sprintf("recovered stuck playback transcodes: count=%d", recovered))
	}
	return recovered, nil
}

func ClaimPlaybackTranscode(store *gorm.DB, resourceID string) bool {
	return storagerepository.NewStore(store).ClaimResourcePlaybackTranscode(resourceID)
}

func MarkPlaybackNone(store *gorm.DB, resource *storagedto.Resource) {
	if resource == nil || resource.PlaybackStatus == storagedto.PlaybackStatusNone {
		return
	}
	previous := resource.PlaybackStatus
	resource.PlaybackStatus = storagedto.PlaybackStatusNone
	resource.PlaybackObjectKey = ""
	resource.PlaybackError = ""
	if err := persistPlaybackFields(store, resource.ID, storagedto.PlaybackStatusNone, "", ""); err != nil {
		resource.PlaybackStatus = previous
	}
}

func RunPlaybackTranscode(store *gorm.DB, resourceID, src, ffmpegPath string) {
	defer observability.RecoverGoroutine("storage_worker", func(r any) {
		_ = persistPlaybackFields(store, resourceID, storagedto.PlaybackStatusFailed, "", clipText(fmt.Sprintf("转码 panic：%v", r), 1000))
	})
	status := storagedto.PlaybackStatusFailed
	objectKey := ""
	errText := ""
	fileName := resourceID + ".mp4"
	dst, err := PlaybackFilePath(fileName)
	if err != nil {
		_ = persistPlaybackFields(store, resourceID, storagedto.PlaybackStatusFailed, "", clipText(err.Error(), 1000))
		return
	}
	if ProbeVideoCodec(dst) == videoCodecH264 {
		status = storagedto.PlaybackStatusReady
		objectKey = fileName
	} else {
		ctx, cancel := kernel.BoundedContext(defaultPlaybackTranscodeTimeout)
		defer cancel()
		if err := runH264Transcode(ctx, ffmpegPath, src, dst); err != nil {
			errText = clipText(err.Error(), 1000)
		} else {
			status = storagedto.PlaybackStatusReady
			objectKey = fileName
		}
	}
	_ = persistPlaybackFields(store, resourceID, status, objectKey, errText)
}

// persistPlaybackFields 只写播放副本状态，不改 Resource.Size，避免把转码产物计入配额。
func persistPlaybackFields(store *gorm.DB, id, status, objectKey, playbackError string) error {
	err := storagerepository.NewStore(store).SaveResourcePlaybackFields(id, status, objectKey, playbackError, playbackPersistMax)
	if err != nil {
		slog.Warn(fmt.Sprintf("playback transcode persist failed: resource=%s error=%v", id, err))
	}
	return err
}

func runH264Transcode(ctx context.Context, ffmpegPath, src, dst string) error {
	return runH264TranscodeWithLimiter(ctx, playbackTranscodeSem, defaultPlaybackTranscodeTimeout, ffmpegPath, src, dst)
}

// runH264TranscodeWithLimiter 在有界并发信号量与超时上下文保护下执行受控 H.264 转码，
// 强制限制输入协议白名单为 file,pipe，并通过临时文件原子落盘避免残片污染。
func runH264TranscodeWithLimiter(ctx context.Context, sem chan struct{}, timeout time.Duration, ffmpegPath, src, dst string) error {
	ctx = kernel.EnsureContext(ctx)
	if timeout <= 0 {
		timeout = defaultPlaybackTranscodeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if sem != nil {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return fmt.Errorf("ffmpeg 转码等待并发槽超时：%w", ctx.Err())
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	tmpDst := fmt.Sprintf("%s.%d.tmp.mp4", dst, time.Now().UnixNano())
	defer func() {
		_ = os.Remove(tmpDst)
	}()
	cmd := exec.CommandContext(ctx, ffmpegPath, "-hide_banner", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file,pipe",
		"-i", src,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-pix_fmt", "yuv420p", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart",
		tmpDst)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("ffmpeg 转码超时（超过 %s）", timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("ffmpeg 转码失败：%s", clipText(msg, 800))
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		return fmt.Errorf("保存转码副本失败：%w", err)
	}
	return nil
}

func clipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func playbackRootDir() string {
	return filepath.Join(filepath.Dir(LocalStorageDataDir()), playbackDirName)
}

func PlaybackFilePath(objectKey string) (string, error) {
	name := filepath.Base(filepath.FromSlash(strings.TrimSpace(objectKey)))
	if name == "" || name == "." || name == ".." {
		return "", errors.New("播放副本路径无效")
	}
	return filepath.Join(playbackRootDir(), name), nil
}

// OpenResourcePlaybackRange 打开本地 H.264 播放副本；未就绪返回 ErrPlaybackNotReady。
func OpenResourcePlaybackRange(resource storagedto.Resource, rangeHeader string) (storage.ObjectStream, error) {
	if resource.Status != storagedto.ResourceStatusReady || !ResourceStoredLocally(resource.Provider) ||
		resource.PlaybackStatus != storagedto.PlaybackStatusReady || strings.TrimSpace(resource.PlaybackObjectKey) == "" {
		return storage.ObjectStream{}, ErrPlaybackNotReady
	}
	path, err := PlaybackFilePath(resource.PlaybackObjectKey)
	if err != nil {
		return storage.ObjectStream{}, ErrPlaybackNotReady
	}
	stream, err := openLocalFileStream(path, rangeHeader)
	if err != nil {
		if os.IsNotExist(err) {
			return storage.ObjectStream{}, ErrPlaybackNotReady
		}
		return storage.ObjectStream{}, err
	}
	stream.MimeType = "video/mp4"
	return stream, nil
}

// HeadResourcePlaybackRange 仅通过 stat 读取本地 H.264 播放副本元信息；未就绪返回 ErrPlaybackNotReady。
func HeadResourcePlaybackRange(resource storagedto.Resource, rangeHeader string) (storage.ObjectStream, error) {
	if resource.Status != storagedto.ResourceStatusReady || !ResourceStoredLocally(resource.Provider) ||
		resource.PlaybackStatus != storagedto.PlaybackStatusReady || strings.TrimSpace(resource.PlaybackObjectKey) == "" {
		return storage.ObjectStream{}, ErrPlaybackNotReady
	}
	path, err := PlaybackFilePath(resource.PlaybackObjectKey)
	if err != nil {
		return storage.ObjectStream{}, ErrPlaybackNotReady
	}
	stream, err := headLocalFileStream(path, rangeHeader)
	if err != nil {
		if os.IsNotExist(err) {
			return storage.ObjectStream{}, ErrPlaybackNotReady
		}
		return storage.ObjectStream{}, err
	}
	stream.MimeType = "video/mp4"
	return stream, nil
}

func DeleteLocalPlaybackObject(playbackKey string) error {
	path, err := PlaybackFilePath(playbackKey)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ProbeVideoCodec 通过 *os.File 的 io.ReaderAt 逐盒跳过大块 mdat/采样表，
// 零整包加载探测 MP4 moov 内首个视频轨编码格式，避免数十 MB 的 moov 盒触发堆分配尖峰。
func ProbeVideoCodec(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() < 8 {
		return ""
	}
	return ProbeVideoCodecFromReaderAt(f, info.Size())
}

// ProbeVideoCodecFromReaderAt 直接基于 io.ReaderAt 与已知文件长度递归遍历 MP4 盒头，
// 仅按需读取 8~16 字节盒头及 stsd 前 16 字节识别视频 fourcc，堆分配恒定为 O(1)。
func ProbeVideoCodecFromReaderAt(r io.ReaderAt, fileSize int64) string {
	if r == nil || fileSize < 8 {
		return ""
	}
	visited := 0
	pos := int64(0)
	for pos+8 <= fileSize && visited < probeMaxVisitedBoxes {
		visited++
		boxType, headerSize, boxSize, err := readMP4BoxHeaderAt(r, pos, fileSize)
		if err != nil {
			return ""
		}
		if boxType == "moov" {
			return probeCodecInMP4Range(r, pos+headerSize, pos+boxSize, 0, &visited)
		}
		pos += boxSize
	}
	return ""
}

func probeCodecInMP4Range(r io.ReaderAt, start, end int64, depth int, visited *int) string {
	if depth > probeMaxBoxDepth || start < 0 || end <= start {
		return ""
	}
	pos := start
	for pos+8 <= end && *visited < probeMaxVisitedBoxes {
		*visited++
		boxType, headerSize, boxSize, err := readMP4BoxHeaderAt(r, pos, end)
		if err != nil {
			return ""
		}
		payloadStart := pos + headerSize
		boxEnd := pos + boxSize
		switch boxType {
		case "stsd":
			if codec := readCodecFromStsdAt(r, payloadStart, boxEnd); codec != "" {
				return codec
			}
		case "moov", "trak", "mdia", "minf", "stbl":
			if codec := probeCodecInMP4Range(r, payloadStart, boxEnd, depth+1, visited); codec != "" {
				return codec
			}
		}
		pos = boxEnd
	}
	return ""
}

func readCodecFromStsdAt(r io.ReaderAt, payloadStart, boxEnd int64) string {
	if boxEnd-payloadStart < 16 {
		return ""
	}
	var head [16]byte
	if _, err := r.ReadAt(head[:], payloadStart); err != nil {
		return ""
	}
	switch string(head[12:16]) {
	case "avc1":
		return videoCodecH264
	case "hvc1", "hev1":
		return VideoCodecH265
	case "av01":
		return videoCodecAV1
	case "vp09":
		return videoCodecVP9
	case "mp4v":
		return VideoCodecMPEG4
	default:
		return ""
	}
}

func readMP4BoxHeaderAt(r io.ReaderAt, pos, limit int64) (boxType string, headerSize int64, boxSize int64, err error) {
	if pos < 0 || limit-pos < 8 {
		return "", 0, 0, io.EOF
	}
	var hdr [16]byte
	if _, err := r.ReadAt(hdr[:8], pos); err != nil {
		return "", 0, 0, err
	}
	size32 := binary.BigEndian.Uint32(hdr[:4])
	boxType = string(hdr[4:8])
	headerSize = 8
	switch size32 {
	case 0:
		// ISO/IEC 14496-12: size == 0 表示盒体延伸至当前容器/文件末尾。
		boxSize = limit - pos
	case 1:
		if limit-pos < 16 {
			return "", 0, 0, io.ErrUnexpectedEOF
		}
		if _, err := r.ReadAt(hdr[8:16], pos+8); err != nil {
			return "", 0, 0, err
		}
		size64 := binary.BigEndian.Uint64(hdr[8:16])
		if size64 < 16 || size64 > uint64(limit-pos) {
			return "", 0, 0, fmt.Errorf("invalid 64-bit box size %d", size64)
		}
		headerSize = 16
		boxSize = int64(size64)
	default:
		boxSize = int64(size32)
	}
	if boxSize < headerSize || boxSize > limit-pos {
		return "", 0, 0, fmt.Errorf("invalid box size %d", boxSize)
	}
	return boxType, headerSize, boxSize, nil
}

func codecFromMoov(moov []byte) string {
	visited := 0
	return probeCodecInMP4Range(bytes.NewReader(moov), 0, int64(len(moov)), 0, &visited)
}
