package dto

import "time"

// TaskTextDelta 保存文本任务可回放的增量片段 DTO（持久化表模型归属 generation/model）。
type TaskTextDelta struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId"`
	TaskID    string    `json:"taskId"`
	Sequence  int64     `json:"sequence"`
	Kind      string    `json:"kind"`
	Content   string    `json:"content"`
	ByteCount int64     `json:"byteCount"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}
