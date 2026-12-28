package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
)

type CanvasLibrarySummary struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Revision     int64            `json:"revision"`
	CreatedAt    string           `json:"createdAt"`
	UpdatedAt    string           `json:"updatedAt"`
	NodeCount    int              `json:"nodeCount"`
	ThumbnailURL string           `json:"thumbnailUrl,omitempty"`
	PreviewNodes []map[string]any `json:"previewNodes"`
}

type CanvasLibraryPage struct {
	Projects []CanvasLibrarySummary `json:"projects"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"pageSize"`
	Total    int64                  `json:"total"`
	HasMore  bool                   `json:"hasMore"`
}

func BuildCanvasLibrarySummary(project canvasmodel.CanvasProject) CanvasLibrarySummary {
	revision := project.Revision
	if revision < 1 {
		revision = 1
	}
	thumbs := parseCanvasPreviewThumbnails(project.PreviewThumbnailsJSON, project.ThumbnailURL)
	thumbnailURL := strings.TrimSpace(project.ThumbnailURL)
	if thumbnailURL == "" && len(thumbs) > 0 {
		thumbnailURL = thumbs[0]
	}
	preview := make([]map[string]any, 0, len(thumbs))
	for i, thumb := range thumbs {
		metadata := map[string]any{}
		if strings.HasPrefix(thumb, "resource:") {
			metadata["storageKey"] = thumb
		} else {
			metadata["content"] = thumb
		}
		id := "thumb"
		if i > 0 {
			id = fmt.Sprintf("thumb-%d", i)
		}
		preview = append(preview, map[string]any{
			"id":       id,
			"type":     "image",
			"position": map[string]int{"x": 0, "y": 0},
			"metadata": metadata,
		})
	}
	return CanvasLibrarySummary{
		ID:           project.ID,
		Title:        project.Title,
		Revision:     revision,
		CreatedAt:    project.CreatedAt,
		UpdatedAt:    project.UpdatedAt,
		NodeCount:    project.NodeCount,
		ThumbnailURL: thumbnailURL,
		PreviewNodes: preview,
	}
}

func parseCanvasPreviewThumbnails(rawJSON, fallbackURL string) []string {
	const maxPreview = 4
	out := make([]string, 0, maxPreview)
	if trimmed := strings.TrimSpace(rawJSON); trimmed != "" && trimmed != "[]" {
		var parsed []string
		if json.Unmarshal([]byte(trimmed), &parsed) == nil {
			for _, item := range parsed {
				if len(out) >= maxPreview {
					break
				}
				if s := strings.TrimSpace(item); s != "" && !strings.HasPrefix(s, "data:") {
					out = append(out, s)
				}
			}
		}
	}
	if len(out) == 0 {
		if fb := strings.TrimSpace(fallbackURL); fb != "" && !strings.HasPrefix(fb, "data:") {
			out = append(out, fb)
		}
	}
	return out
}

func truncateCanvasRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}
