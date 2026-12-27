package canvas

import (
	"regexp"
	"strings"
)

var (
	canvasVideoResourceKeyPattern  = regexp.MustCompile(`^resource:([a-zA-Z0-9_-]+)$`)
	canvasVideoResourceFilePattern = regexp.MustCompile(`^/api/resources/[a-zA-Z0-9_-]+/file(?:\?.*)?$`)
)

// ResolveCanvasVideoSource 统一解析视频分析来源：storageKey 是持久资源身份，优先解析为站内资源地址；
// 其次才使用 content 中非临时的站内资源地址或 HTTP(S) 地址。data:/blob: 临时预览不可作为分析源。
// 返回的 /api/resources/<id>/file 仍由 OpenCanvasVideoAnalysisURL 校验当前账号资源归属。
func ResolveCanvasVideoSource(storageKey, content string) (string, error) {
	if resolved, ok := normalizeCanvasVideoSource(storageKey); ok {
		return resolved, nil
	}
	if resolved, ok := normalizeCanvasVideoSource(content); ok {
		return resolved, nil
	}
	if strings.TrimSpace(storageKey) == "" && strings.TrimSpace(content) == "" {
		return "", ErrCanvasVideoInvalidSource
	}
	raw := strings.TrimSpace(storageKey)
	if raw == "" {
		raw = strings.TrimSpace(content)
	}
	if strings.HasPrefix(raw, "data:") || strings.HasPrefix(raw, "blob:") {
		return "", ErrCanvasVideoSourceUnavailable
	}
	return "", ErrCanvasVideoInvalidSource
}

func normalizeCanvasVideoSource(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if match := canvasVideoResourceKeyPattern.FindStringSubmatch(raw); match != nil {
		return "/api/resources/" + match[1] + "/file", true
	}
	if canvasVideoResourceFilePattern.MatchString(raw) {
		return raw, true
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw, true
	}
	return "", false
}
