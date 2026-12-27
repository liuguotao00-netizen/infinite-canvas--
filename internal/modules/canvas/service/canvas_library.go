package service

import (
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
	preview := make([]map[string]any, 0, 1)
	thumbnailURL := strings.TrimSpace(project.ThumbnailURL)
	if thumbnailURL != "" {
		metadata := map[string]any{}
		if strings.HasPrefix(thumbnailURL, "resource:") {
			metadata["storageKey"] = thumbnailURL
		} else {
			metadata["content"] = thumbnailURL
		}
		preview = append(preview, map[string]any{
			"id":       "thumb",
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

func truncateCanvasRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}
