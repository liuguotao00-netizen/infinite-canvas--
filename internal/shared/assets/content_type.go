package assets

import (
	"mime"
	"strings"
)

// IsInlineMediaType 仅允许可安全内联展示的栅格图片、音频、视频；SVG/XML/HTML/脚本一律排除。
func IsInlineMediaType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil || strings.HasSuffix(mediaType, "+xml") || mediaType == "image/svg" || mediaType == "image/svg+xml" {
		return false
	}
	return strings.HasPrefix(mediaType, "image/") || strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/")
}

func inlineMediaType(value string) bool {
	return IsInlineMediaType(value)
}

// IsExecutableContentType 识别会在浏览器同源上下文执行脚本/渲染主动内容的 MIME。
func IsExecutableContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(value))
	if err != nil {
		return false
	}
	mediaType = strings.ToLower(mediaType)
	if strings.HasSuffix(mediaType, "+xml") {
		return true
	}
	switch mediaType {
	case "text/html", "application/xhtml+xml", "text/xml", "application/xml",
		"image/svg", "image/svg+xml",
		"application/javascript", "text/javascript", "application/ecmascript", "text/ecmascript",
		"application/x-javascript", "application/x-sh", "text/x-shellscript", "text/css",
		"application/xhtml", "application/xml-dtd":
		return true
	default:
		return false
	}
}
