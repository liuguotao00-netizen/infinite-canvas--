package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// ErrPlaybackNotReady 表示资源没有可用的浏览器兼容播放副本，file 端点应回退原件。
var ErrPlaybackNotReady = errors.New("播放副本尚未就绪")

const (
	playbackDirName    = "playback"
	videoCodecH264     = "h264"
	videoCodecH265     = "h265"
	videoCodecAV1      = "av1"
	videoCodecVP9      = "vp9"
	videoCodecMPEG4    = "mpeg4"
	probeMaxMoovSize   = 128 << 20
	playbackPersistMax = 3
)

func schedulePlaybackTranscode(resourceID string) {
	go maybeStartPlaybackTranscode(resourceID)
}

func maybeStartPlaybackTranscode(resourceID string) {
	resource, err := repository.GetResource(resourceID)
	if err != nil || resource.Kind != "video" || resource.Status != model.ResourceStatusReady {
		return
	}
	if !resourceStoredLocally(resource.Provider) {
		markPlaybackNone(&resource)
		return
	}
	if resource.PlaybackStatus != "" && resource.PlaybackStatus != model.PlaybackStatusNone {
		return
	}
	src, err := localObjectPath(resource.ObjectKey)
	if err != nil {
		markPlaybackNone(&resource)
		return
	}
	switch probeVideoCodec(src) {
	case videoCodecH265, videoCodecMPEG4:
		ffmpegPath, ffmpegErr := resolvePlaybackFFmpeg(context.Background())
		if ffmpegErr != nil {
			markPlaybackNone(&resource)
			return
		}
		if !claimPlaybackTranscode(resource.ID) {
			return
		}
		runPlaybackTranscode(resource.ID, src, ffmpegPath)
	default:
		markPlaybackNone(&resource)
	}
}

func resolvePlaybackFFmpeg(ctx context.Context) (string, error) {
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path, nil
	}
	return PrepareCanvasVideoFFmpeg(ctx)
}

func claimPlaybackTranscode(resourceID string) bool {
	db, err := repository.DB()
	if err != nil {
		return false
	}
	res := db.Model(&model.Resource{}).
		Where("id = ? AND (playback_status = '' OR playback_status IS NULL OR playback_status = ?)", resourceID, model.PlaybackStatusNone).
		Updates(map[string]any{"playback_status": model.PlaybackStatusProcessing, "playback_error": "", "updated_at": time.Now()})
	return res.Error == nil && res.RowsAffected > 0
}

func markPlaybackNone(resource *model.Resource) {
	if resource == nil || resource.PlaybackStatus == model.PlaybackStatusNone {
		return
	}
	previous := resource.PlaybackStatus
	resource.PlaybackStatus = model.PlaybackStatusNone
	resource.PlaybackObjectKey = ""
	resource.PlaybackError = ""
	if err := persistPlaybackFields(resource.ID, model.PlaybackStatusNone, "", ""); err != nil {
		resource.PlaybackStatus = previous
	}
}

func runPlaybackTranscode(resourceID, src, ffmpegPath string) {
	defer func() {
		if r := recover(); r != nil {
			_ = persistPlaybackFields(resourceID, model.PlaybackStatusFailed, "", clipText(fmt.Sprintf("转码 panic：%v", r), 1000))
		}
	}()
	status := model.PlaybackStatusFailed
	objectKey := ""
	errText := ""
	fileName := resourceID + ".mp4"
	dst, err := playbackFilePath(fileName)
	if err != nil {
		_ = persistPlaybackFields(resourceID, model.PlaybackStatusFailed, "", clipText(err.Error(), 1000))
		return
	}
	if probeVideoCodec(dst) == videoCodecH264 {
		status = model.PlaybackStatusReady
		objectKey = fileName
	} else if err := runH264Transcode(ffmpegPath, src, dst); err != nil {
		errText = clipText(err.Error(), 1000)
	} else {
		status = model.PlaybackStatusReady
		objectKey = fileName
	}
	_ = persistPlaybackFields(resourceID, status, objectKey, errText)
}

// persistPlaybackFields 只写播放副本状态，不改 Resource.Size，避免把转码产物计入配额。
func persistPlaybackFields(id, status, objectKey, playbackError string) error {
	db, err := repository.DB()
	if err != nil {
		return err
	}
	var last error
	for attempt := 1; attempt <= playbackPersistMax; attempt++ {
		last = db.Model(&model.Resource{}).Where("id = ?", id).Updates(map[string]any{
			"playback_status": status, "playback_object_key": objectKey, "playback_error": playbackError,
			"updated_at": time.Now(),
		}).Error
		if last == nil {
			return nil
		}
	}
	log.Printf("playback transcode persist failed: resource=%s error=%v", id, last)
	return last
}

func runH264Transcode(ffmpegPath, src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	cmd := exec.Command(ffmpegPath, "-hide_banner", "-loglevel", "error", "-y",
		"-i", src,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-pix_fmt", "yuv420p", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart",
		dst)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("ffmpeg 转码失败：%s", clipText(msg, 800))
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
	return filepath.Join(filepath.Dir(localStorageDataDir()), playbackDirName)
}

func playbackFilePath(objectKey string) (string, error) {
	name := filepath.Base(filepath.FromSlash(strings.TrimSpace(objectKey)))
	if name == "" || name == "." || name == ".." {
		return "", errors.New("播放副本路径无效")
	}
	return filepath.Join(playbackRootDir(), name), nil
}

// OpenResourcePlaybackRange 打开本地 H.264 播放副本；未就绪返回 ErrPlaybackNotReady。
func OpenResourcePlaybackRange(resource model.Resource, rangeHeader string) (storageObjectStream, error) {
	if resource.Status != model.ResourceStatusReady || !resourceStoredLocally(resource.Provider) ||
		resource.PlaybackStatus != model.PlaybackStatusReady || strings.TrimSpace(resource.PlaybackObjectKey) == "" {
		return storageObjectStream{}, ErrPlaybackNotReady
	}
	path, err := playbackFilePath(resource.PlaybackObjectKey)
	if err != nil {
		return storageObjectStream{}, ErrPlaybackNotReady
	}
	stream, err := openLocalFileStream(path, rangeHeader)
	if err != nil {
		if os.IsNotExist(err) {
			return storageObjectStream{}, ErrPlaybackNotReady
		}
		return storageObjectStream{}, err
	}
	stream.MimeType = "video/mp4"
	return stream, nil
}

func deleteLocalPlaybackObject(playbackKey string) error {
	path, err := playbackFilePath(playbackKey)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func probeVideoCodec(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var moovSize int64
	var moovData []byte
	pos := int64(0)
	for {
		boxType, size, err := readMP4BoxHeaderAt(f, pos)
		if err != nil {
			return ""
		}
		switch boxType {
		case "moov":
			if size > probeMaxMoovSize {
				return ""
			}
			moovData = make([]byte, size-8)
			if _, err := f.ReadAt(moovData, pos+8); err != nil {
				return ""
			}
			moovSize = size
		}
		pos += size
		if moovSize != 0 {
			break
		}
		if size < 8 {
			return ""
		}
	}
	return codecFromMoov(moovData)
}

func readMP4BoxHeaderAt(r io.ReaderAt, pos int64) (string, int64, error) {
	var hdr [16]byte
	if _, err := r.ReadAt(hdr[:8], pos); err != nil {
		return "", 0, err
	}
	size := int64(binary.BigEndian.Uint32(hdr[:4]))
	boxType := string(hdr[4:8])
	if size == 1 {
		if _, err := r.ReadAt(hdr[8:16], pos+8); err != nil {
			return "", 0, err
		}
		size = int64(binary.BigEndian.Uint64(hdr[8:16]))
	}
	if size < 8 {
		return "", 0, fmt.Errorf("invalid box size %d", size)
	}
	return boxType, size, nil
}

func codecFromMoov(moov []byte) string {
	for _, stsdBody := range boxBodies(moov, "stsd") {
		if stsdBody+16 > len(moov) {
			continue
		}
		fourcc := string(moov[stsdBody+12 : stsdBody+16])
		switch fourcc {
		case "avc1":
			return videoCodecH264
		case "hvc1", "hev1":
			return videoCodecH265
		case "av01":
			return videoCodecAV1
		case "vp09":
			return videoCodecVP9
		case "mp4v":
			return videoCodecMPEG4
		}
	}
	return ""
}

func boxBodies(data []byte, want string) []int {
	var out []int
	var walk func(start, end int)
	walk = func(start, end int) {
		pos := start
		for pos+8 <= end {
			size := int(binary.BigEndian.Uint32(data[pos : pos+4]))
			boxType := string(data[pos+4 : pos+8])
			hdr := 8
			if size == 1 {
				if pos+16 > end {
					return
				}
				size = int(binary.BigEndian.Uint64(data[pos+8 : pos+16]))
				hdr = 16
			}
			if size < 8 || pos+size > end {
				return
			}
			if boxType == want {
				out = append(out, pos+hdr)
			}
			switch boxType {
			case "moov", "trak", "mdia", "minf", "stbl":
				walk(pos+hdr, pos+size)
			}
			pos += size
		}
	}
	walk(0, len(data))
	return out
}
