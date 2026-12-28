package dto

// CanvasProject 是画布项目的对外只读元数据投影（不含数据库持久化标签）。
type CanvasProject struct {
	OwnerKey              string `json:"ownerKey"`
	ID                    string `json:"id"`
	ProjectData           string `json:"projectData"`
	Title                 string `json:"title"`
	NodeCount             int    `json:"nodeCount"`
	ThumbnailURL          string `json:"thumbnailUrl"`
	PreviewThumbnailsJSON string `json:"previewThumbnailsJson"`
	Revision              int64  `json:"revision"`
	CreatedAt             string `json:"createdAt"`
	UpdatedAt             string `json:"updatedAt"`
}
