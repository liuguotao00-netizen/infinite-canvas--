package service

import (
	"encoding/json"
	"strings"

	taskstate "mfncanvas/internal/shared/taskstate"
)

const (
	TaskQueryNoExecutor   = "no_executor"
	TaskQueryUnsupported  = "unsupported"
	TaskQueryUnauthorized = "unauthorized"
	TaskQueryPending      = "pending"
	TaskQueryFailed       = "query_failed"
	TaskQueryTerminal     = "terminal"
)

// TaskQueryRequest 是账单核查向 generation/workflows 发起的只读查单请求。
type TaskQueryRequest struct {
	TaskID            string
	UserID            string
	ExecutionKind     string
	ProviderRequestID string
	BillingOrderID    string
}

// TaskQueryTokenUsage 与账单 Token 证据字段对齐，供 workflows 在不导入 billing 的前提下回传用量。
type TaskQueryTokenUsage struct {
	InputTokens      int64  `json:"inputTokens,omitempty"`
	OutputTokens     int64  `json:"outputTokens,omitempty"`
	CachedTokens     int64  `json:"cachedTokens,omitempty"`
	CacheWriteTokens int64  `json:"cacheWriteTokens,omitempty"`
	Available        bool   `json:"available"`
	Source           string `json:"source,omitempty"`
	Error            string `json:"error,omitempty"`
}

// TaskQueryEvidence 与 billingdto.SettlementEvidence JSON 字段对齐，查单过程只组装不落库。
type TaskQueryEvidence struct {
	TaskType                string               `json:"taskType,omitempty"`
	ModelKey                string               `json:"modelKey,omitempty"`
	ChannelID               string               `json:"channelId,omitempty"`
	Capability              string               `json:"capability,omitempty"`
	BillingMode             string               `json:"billingMode,omitempty"`
	ProviderRequestID       string               `json:"providerRequestId,omitempty"`
	TokenUsage              *TaskQueryTokenUsage `json:"tokenUsage,omitempty"`
	AudioDurationMs         int64                `json:"audioDurationMs,omitempty"`
	AudioEvidenceSource     string               `json:"audioEvidenceSource,omitempty"`
	AudioEvidenceError      string               `json:"audioEvidenceError,omitempty"`
	VideoSeconds            int64                `json:"videoSeconds,omitempty"`
	ReferenceVideoSeconds   int64                `json:"referenceVideoSeconds,omitempty"`
	SubmissionOutcome       string               `json:"submissionOutcome,omitempty"`
	UpstreamSucceeded       bool                 `json:"upstreamSucceeded,omitempty"`
	UpstreamFailed          bool                 `json:"upstreamFailed,omitempty"`
	ResultPersistenceFailed bool                 `json:"resultPersistenceFailed,omitempty"`
	MediaRecovery           bool                 `json:"mediaRecovery,omitempty"`
	Delivered               bool                 `json:"delivered,omitempty"`
	ProviderSubmitted       bool                 `json:"providerSubmitted,omitempty"`
	TextStreamDegraded      bool                 `json:"textStreamDegraded,omitempty"`
	Summary                 string               `json:"summary,omitempty"`
	RecordedAt              string               `json:"recordedAt,omitempty"`
}

// TaskQueryResult 是执行器只读查单结果。Kind 必须明确区分不支持、无权、未决与终态。
type TaskQueryResult struct {
	Kind              string
	Status            string
	ProviderRequestID string
	Evidence          TaskQueryEvidence
	Message           string
}

// RealProviderRequestID 只接受真实上游号；空值或与内部任务 ID 相同都视为尚未绑定。
func RealProviderRequestID(taskID, candidate string) string {
	id := strings.TrimSpace(candidate)
	if id == "" || id == strings.TrimSpace(taskID) {
		return ""
	}
	return id
}

// TaskStatusTerminal 判断任务状态是否已进入成功/失败/取消终态。
func TaskStatusTerminal(status string) bool {
	switch taskstate.TaskStatus(strings.TrimSpace(status)) {
	case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
		return true
	default:
		return false
	}
}

// DecodeTaskQueryEvidence 解析已落库证据；空值或损坏数据返回空结构，由结算侧转待核对。
func DecodeTaskQueryEvidence(raw string) TaskQueryEvidence {
	var evidence TaskQueryEvidence
	if strings.TrimSpace(raw) == "" {
		return evidence
	}
	_ = json.Unmarshal([]byte(raw), &evidence)
	return evidence
}

// EncodeTaskQueryEvidence 把查单证据编码为与账单快照相同的 JSON。
func EncodeTaskQueryEvidence(evidence TaskQueryEvidence) string {
	raw, err := json.Marshal(evidence)
	if err != nil || string(raw) == "null" {
		return ""
	}
	return string(raw)
}
