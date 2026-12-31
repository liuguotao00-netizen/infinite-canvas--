package document

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"mfncanvas/internal/shared/anchorcard"
)

const (
	maxCanvasProjectTitleRunes = 200
	maxCanvasPreviewThumbnails = 4
)

// CanvasProjectSummary 是画布列表与库卡片所需的权威标量摘要（全仓唯一提取实现）。
type CanvasProjectSummary struct {
	Title                 string
	NodeCount             int
	ThumbnailURL          string
	PreviewThumbnails     []string
	PreviewThumbnailsJSON string
}

// ExtractCanvasProjectSummaryFromNodes 直接基于内存节点切片提取画布摘要（零反序列化），
// 一次收集标题（截断 200 rune）、节点总数、首图与最多 4 张媒体/锚点卡主图缩略图。
func ExtractCanvasProjectSummaryFromNodes(rawTitle string, nodes []map[string]any) CanvasProjectSummary {
	title := truncateSummaryRunes(strings.TrimSpace(rawTitle), maxCanvasProjectTitleRunes)
	thumbs := make([]string, 0, maxCanvasPreviewThumbnails)
	seen := make(map[string]struct{}, maxCanvasPreviewThumbnails)

	appendThumb := func(thumb string) {
		if thumb == "" || len(thumbs) >= maxCanvasPreviewThumbnails {
			return
		}
		if _, dup := seen[thumb]; dup {
			return
		}
		seen[thumb] = struct{}{}
		thumbs = append(thumbs, thumb)
	}

	for _, node := range nodes {
		if len(thumbs) >= maxCanvasPreviewThumbnails {
			break
		}
		nodeType, _ := node["type"].(string)
		switch nodeType {
		case "image", "video", "panorama":
			if meta, _ := node["metadata"].(map[string]any); meta != nil {
				appendThumb(firstValidThumbnail(meta))
			}
		case "character", "product":
			if primary, ok := anchorcard.PrimaryImage(node); ok {
				if thumb := sanitizeSummaryThumb(primary.StorageKey); thumb != "" {
					appendThumb(thumb)
				} else if thumb := sanitizeSummaryThumb(primary.PreviewURL); thumb != "" {
					appendThumb(thumb)
				}
			}
		}
	}
	thumbnailURL := ""
	if len(thumbs) > 0 {
		thumbnailURL = thumbs[0]
	}
	thumbsJSON := "[]"
	if len(thumbs) > 0 {
		if encoded, err := json.Marshal(thumbs); err == nil {
			thumbsJSON = string(encoded)
		}
	}
	return CanvasProjectSummary{
		Title:                 title,
		NodeCount:             len(nodes),
		ThumbnailURL:          thumbnailURL,
		PreviewThumbnails:     thumbs,
		PreviewThumbnailsJSON: thumbsJSON,
	}
}

// ExtractCanvasProjectSummary 按需解析画布 JSON 原文的 title 与 nodes 提取权威摘要。
func ExtractCanvasProjectSummary(projectData string) CanvasProjectSummary {
	if strings.TrimSpace(projectData) == "" {
		return CanvasProjectSummary{PreviewThumbnailsJSON: "[]"}
	}
	var doc struct {
		Title string           `json:"title"`
		Nodes []map[string]any `json:"nodes"`
	}
	if json.Unmarshal([]byte(projectData), &doc) != nil {
		return CanvasProjectSummary{PreviewThumbnailsJSON: "[]"}
	}
	return ExtractCanvasProjectSummaryFromNodes(doc.Title, doc.Nodes)
}

func firstValidThumbnail(meta map[string]any) string {
	for _, key := range []string{"storageKey", "previewContent", "content"} {
		if thumb := sanitizeSummaryThumb(meta[key]); thumb != "" {
			return thumb
		}
	}
	return ""
}

func sanitizeSummaryThumb(raw any) string {
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.HasPrefix(trimmed, "data:") || len(trimmed) > 512 {
		return ""
	}
	return trimmed
}

func truncateSummaryRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}
