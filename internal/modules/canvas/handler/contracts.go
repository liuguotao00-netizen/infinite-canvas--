package canvas

type CanvasProject struct {
	OwnerKey    string `json:"ownerKey"`
	ID          string `json:"id"`
	ProjectData string `json:"projectData"`
	Revision    int64  `json:"revision"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
	DeletedAt   string `json:"deletedAt"`
}
