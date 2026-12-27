package service

import (
	"bytes"
	"errors"
	"net/http"
	"strings"

	"mfncanvas/internal/shared/assets"
)

// validateStoredMediaType 拒绝 HTML/SVG/XML/脚本等可执行内容、HLS/ffconcat 播放清单魔数，
// 以及纯文本冒充音视频的上传，同时检查声明值与内容嗅探值。
func validateStoredMediaType(declared string, probe []byte) (string, error) {
	declared = strings.TrimSpace(declared)
	if declared == "" && len(probe) > 0 {
		declared = http.DetectContentType(probe)
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if assets.IsExecutableContentType(mediaType) {
		return "", errors.New("不允许上传可执行或主动内容文件")
	}
	if isForbiddenMediaPlaylistType(mediaType) {
		return "", errors.New("不允许上传播放列表或媒体拼接清单文件")
	}
	if len(probe) > 0 {
		if len(probe) > 512 {
			probe = probe[:512]
		}
		if hasForbiddenPlaylistMagic(probe) {
			return "", errors.New("不允许上传播放列表或 FFmpeg 拼接清单文件")
		}
		detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(probe), ";")[0]))
		if assets.IsExecutableContentType(detected) {
			return "", errors.New("不允许上传可执行或主动内容文件")
		}
		if (strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "audio/")) && strings.HasPrefix(detected, "text/") {
			return "", errors.New("文件内容与声明的音视频类型不匹配")
		}
	}
	return mediaType, nil
}

func isForbiddenMediaPlaylistType(mediaType string) bool {
	switch mediaType {
	case "application/vnd.apple.mpegurl",
		"application/x-mpegurl",
		"application/mpegurl",
		"audio/mpegurl",
		"audio/x-mpegurl",
		"video/x-mpegurl",
		"audio/x-scpls":
		return true
	default:
		return false
	}
}

// hasForbiddenPlaylistMagic 拦截 #EXTM3U（HLS/M3U）与 ffconcat（FFmpeg concat demuxer）魔数，
// 防止恶意文本文件诱发 ffprobe/ffmpeg 本地文件读取或 SSRF。
func hasForbiddenPlaylistMagic(probe []byte) bool {
	trimmed := bytes.TrimPrefix(probe, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) == 0 {
		return false
	}
	lower := strings.ToLower(string(trimmed))
	return strings.HasPrefix(lower, "#extm3u") ||
		strings.HasPrefix(lower, "#ext-x-") ||
		strings.HasPrefix(lower, "ffconcat")
}
