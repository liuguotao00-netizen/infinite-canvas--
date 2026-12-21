package dto

import "time"

type CallMetric struct {
	ID, UserID, ChannelID, TaskID, Capability, RequestKind, KindLabel, Model, Status, Error, ErrorCode, BillingOrderID string
	DurationMs, InputTokens, OutputTokens, CachedTokens                                                                int64
	StatusCode, MediaCount, VideoSeconds                                                                               int
	UsageAvailable                                                                                                     bool
	CreatedAt                                                                                                          time.Time
}
