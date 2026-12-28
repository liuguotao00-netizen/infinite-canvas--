package document

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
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
// 一次收集标题（截断 200 rune）、节点总数、首图及最多 4 张媒体缩略图。
func ExtractCanvasProjectSummaryFromNodes(rawTitle string, nodes []map[string]any) CanvasProjectSummary {
	title := truncateSummaryRunes(strings.TrimSpace(rawTitle), maxCanvasProjectTitleRunes)
	thumbs := make([]string, 0, maxCanvasPreviewThumbnails)
	seen := make(map[string]struct{}, maxCanvasPreviewThumbnails)
	for _, node := range nodes {
		if len(thumbs) >= maxCanvasPreviewThumbnails {
			break
		}
		nodeType, _ := node["type"].(string)
		if nodeType != "image" && nodeType != "video" && nodeType != "panorama" {
			continue
		}
		meta, _ := node["metadata"].(map[string]any)
		if meta == nil {
			continue
		}
		if thumb := firstValidThumbnail(meta); thumb != "" {
			if _, dup := seen[thumb]; dup {
				continue
			}
			seen[thumb] = struct{}{}
			thumbs = append(thumbs, thumb)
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
		if raw, ok := meta[key].(string); ok {
			trimmed := strings.TrimSpace(raw)
			if trimmed != "" && !strings.HasPrefix(trimmed, "data:") && len(trimmed) <= 512 {
				return trimmed
			}
		}
	}
	return ""
}

func truncateSummaryRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}
