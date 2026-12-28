package dto

import "time"

// CanvasSnapshotSummary 是整画布历史快照列表项（不含大字段 payloadJson）。
type CanvasSnapshotSummary struct {
	ID           string    `json:"id"`
	CanvasID     string    `json:"canvasId"`
	Revision     int64     `json:"revision"`
	Reason       string    `json:"reason"`
	Title        string    `json:"title"`
	NodeCount    int       `json:"nodeCount"`
	StorageBytes int64     `json:"storageBytes"`
	CreatedAt    time.Time `json:"createdAt"`
}

// CanvasSnapshotDetail 是单条整画布历史快照详情（含完整画布 JSON 文档）。
type CanvasSnapshotDetail struct {
	CanvasSnapshotSummary
	PayloadJSON string `json:"payloadJson"`
}

// CanvasHistoryList 是画布历史快照列表响应载荷。
type CanvasHistoryList struct {
	Snapshots       []CanvasSnapshotSummary `json:"snapshots"`
	CurrentRevision int64                   `json:"currentRevision"`
}
