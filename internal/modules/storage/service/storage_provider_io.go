package service

import (
	"strings"
)

// ExtensionForContentType 是全仓唯一的 MIME 类型到文件扩展名权威映射表，
// 覆盖常见图片、视频、音频及通用文档类型，未命中时回退 .bin。
func ExtensionForContentType(contentType string) string {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch mime {
	// 图片
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	case "image/avif":
		return ".avif"
	case "image/heic":
		return ".heic"
	case "image/heif":
		return ".heif"
	case "image/tiff":
		return ".tiff"
	case "image/svg+xml":
		return ".svg"
	// 视频
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "video/quicktime":
		return ".mov"
	case "video/x-matroska":
		return ".mkv"
	case "video/x-msvideo":
		return ".avi"
	case "video/mpeg":
		return ".mpeg"
	case "video/3gpp":
		return ".3gp"
	case "video/3gpp2":
		return ".3g2"
	case "video/ogg":
		return ".ogv"
	// 音频
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return ".wav"
	case "audio/flac", "audio/x-flac":
		return ".flac"
	case "audio/ogg", "audio/opus":
		return ".ogg"
	case "audio/aac", "audio/x-aac":
		return ".aac"
	case "audio/mp4", "audio/x-m4a", "audio/m4a":
		return ".m4a"
	case "audio/webm":
		return ".weba"
	case "audio/aiff", "audio/x-aiff":
		return ".aiff"
	case "audio/amr":
		return ".amr"
	case "audio/ac3":
		return ".ac3"
	case "audio/x-caf":
		return ".caf"
	// 文本/文档
	case "text/plain":
		return ".txt"
	case "application/json":
		return ".json"
	case "application/pdf":
		return ".pdf"
	default:
		return ".bin"
	}
}
