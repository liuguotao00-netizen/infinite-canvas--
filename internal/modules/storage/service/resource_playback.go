package service

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"

	gorm "gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/storage"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrPlaybackNotReady 表示资源没有可用的浏览器兼容播放副本，file 端点应回退原件。
var ErrPlaybackNotReady = errors.New("播放副本尚未就绪")

const (
	playbackDirName    = "playback"
	videoCodecH264     = "h264"
	VideoCodecH265     = "h265"
	videoCodecAV1      = "av1"
	videoCodecVP9      = "vp9"
	VideoCodecMPEG4    = "mpeg4"
	probeMaxMoovSize   = 128 << 20
	playbackPersistMax = 3
)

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
	defer func() {
		if r := recover(); r != nil {
			_ = persistPlaybackFields(store, resourceID, storagedto.PlaybackStatusFailed, "", clipText(fmt.Sprintf("转码 panic：%v", r), 1000))
		}
	}()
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
	} else if err := runH264Transcode(ffmpegPath, src, dst); err != nil {
		errText = clipText(err.Error(), 1000)
	} else {
		status = storagedto.PlaybackStatusReady
		objectKey = fileName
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

func ProbeVideoCodec(path string) string {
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
			return VideoCodecH265
		case "av01":
			return videoCodecAV1
		case "vp09":
			return videoCodecVP9
		case "mp4v":
			return VideoCodecMPEG4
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
