package assets

import (
	"mime"
	"strings"
)

// inlineMediaType 排除 SVG 等主动内容；其他文档与未知格式走受控附件交付。
func inlineMediaType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil || strings.HasSuffix(mediaType, "+xml") || mediaType == "image/svg" {
		return false
	}
	return strings.HasPrefix(mediaType, "image/") || strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/")
}
