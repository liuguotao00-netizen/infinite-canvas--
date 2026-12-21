package dto

type ImageOutputUsage struct {
	Index  int   `json:"index"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

type ImageBillingUsage struct {
	InputImages int64              `json:"inputImages"`
	Outputs     []ImageOutputUsage `json:"outputs"`
	Source      string             `json:"source,omitempty"`
}
