package dto

import (
	"encoding/json"
	"strings"
)

// 任务终态计费结果状态（与 tasks.status 对齐）。
const (
	TaskOutcomeSucceeded = "succeeded"
	TaskOutcomeFailed    = "failed"
	TaskOutcomeCancelled = "cancelled"
)

// 任务提交结果分类，用于判断失败/取消时是否可安全自动退款。
const (
	SubmissionOutcomeNotSubmitted = "not_submitted"
	SubmissionOutcomeAccepted     = "accepted"
	SubmissionOutcomeUnknown      = "unknown"
)

// 音频时长证据来源。
const (
	AudioEvidenceFFmpeg      = "ffmpeg"
	AudioEvidenceMetadata    = "metadata"
	AudioEvidenceUnavailable = "unavailable"
)

// SettlementTokenUsage 是成功写入任务的 Token 用量证据快照。
type SettlementTokenUsage struct {
	InputTokens      int64  `json:"inputTokens,omitempty"`
	OutputTokens     int64  `json:"outputTokens,omitempty"`
	CachedTokens     int64  `json:"cachedTokens,omitempty"`
	CacheWriteTokens int64  `json:"cacheWriteTokens,omitempty"`
	Available        bool   `json:"available"`
	Source           string `json:"source,omitempty"`
	Error            string `json:"error,omitempty"`
}

// SettlementEvidence 是任务终态时写入 tasks.settlement_evidence_json 的计费证据快照。
// 后台对账 worker 只依赖该快照与账单快照重放结算，不再读取旧 ResultJSON。
type SettlementEvidence struct {
	TaskType              string                `json:"taskType,omitempty"`
	ModelKey              string                `json:"modelKey,omitempty"`
	ChannelID             string                `json:"channelId,omitempty"`
	Capability            string                `json:"capability,omitempty"`
	BillingMode           string                `json:"billingMode,omitempty"`
	ProviderRequestID     string                `json:"providerRequestId,omitempty"`
	TokenUsage            *SettlementTokenUsage `json:"tokenUsage,omitempty"`
	AudioDurationMs       int64                 `json:"audioDurationMs,omitempty"`
	AudioEvidenceSource   string                `json:"audioEvidenceSource,omitempty"`
	AudioEvidenceError    string                `json:"audioEvidenceError,omitempty"`
	VideoSeconds          int64                 `json:"videoSeconds,omitempty"`
	ReferenceVideoSeconds int64                 `json:"referenceVideoSeconds,omitempty"`
	ImageUsage            *ImageBillingUsage    `json:"imageUsage,omitempty"`
	// 失败/取消终态判定事实。
	SubmissionOutcome       string `json:"submissionOutcome,omitempty"`
	UpstreamSucceeded       bool   `json:"upstreamSucceeded,omitempty"`
	UpstreamFailed          bool   `json:"upstreamFailed,omitempty"`
	ResultPersistenceFailed bool   `json:"resultPersistenceFailed,omitempty"`
	MediaRecovery           bool   `json:"mediaRecovery,omitempty"`
	Delivered               bool   `json:"delivered,omitempty"`
	ProviderSubmitted       bool   `json:"providerSubmitted,omitempty"`
	TextStreamDegraded      bool   `json:"textStreamDegraded,omitempty"`
	Summary                 string `json:"summary,omitempty"`
	RecordedAt              string `json:"recordedAt,omitempty"`
}

// EncodeSettlementEvidence 把证据快照编码为持久化 JSON。
func EncodeSettlementEvidence(evidence SettlementEvidence) string {
	raw, err := json.Marshal(evidence)
	if err != nil || string(raw) == "null" {
		return ""
	}
	return string(raw)
}

// DecodeSettlementEvidence 解析持久化的证据快照；空值或损坏数据返回空结构，由结算侧标记待核对。
func DecodeSettlementEvidence(raw string) SettlementEvidence {
	var evidence SettlementEvidence
	if strings.TrimSpace(raw) == "" {
		return evidence
	}
	_ = json.Unmarshal([]byte(raw), &evidence)
	return evidence
}

// TaskSettlementOutcome 是任务终态与账单终态在同一事务内收敛时传入的完整结果。
type TaskSettlementOutcome struct {
	Status            string             `json:"status"`
	Reason            string             `json:"reason,omitempty"`
	Review            bool               `json:"review,omitempty"`
	ProviderRequestID string             `json:"providerRequestId,omitempty"`
	Evidence          SettlementEvidence `json:"evidence"`
}
