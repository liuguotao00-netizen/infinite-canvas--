package service

import (
	"errors"
	"net/http"
	"strings"

	"mfncanvas/internal/shared/assets"
)

// validateStoredMediaType 拒绝 HTML/SVG/XML/脚本等可执行内容，并同时检查声明值与内容嗅探值。
func validateStoredMediaType(declared string, probe []byte) (string, error) {
	declared = strings.TrimSpace(declared)
	if declared == "" && len(probe) > 0 {
		declared = http.DetectContentType(probe)
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if assets.IsExecutableContentType(mediaType) {
		return "", errors.New("不允许上传可执行或主动内容文件")
	}
	if len(probe) > 0 {
		if len(probe) > 512 {
			probe = probe[:512]
		}
		detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(probe), ";")[0]))
		if assets.IsExecutableContentType(detected) {
			return "", errors.New("不允许上传可执行或主动内容文件")
		}
	}
	return mediaType, nil
}
