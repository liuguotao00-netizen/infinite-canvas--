package application

import "encoding/json"

// WorkflowSettlementEvidence 与 billing SettlementEvidence JSON 契约保持一致，
// 写入 tasks.settlement_evidence_json 供终态 Finalize 与后台对账 worker 重放。
type WorkflowSettlementEvidence struct {
	TaskType                string `json:"taskType,omitempty"`
	ModelKey                string `json:"modelKey,omitempty"`
	ChannelID               string `json:"channelId,omitempty"`
	Capability              string `json:"capability,omitempty"`
	BillingMode             string `json:"billingMode,omitempty"`
	ProviderRequestID       string `json:"providerRequestId,omitempty"`
	AudioDurationMs         int64  `json:"audioDurationMs,omitempty"`
	AudioEvidenceSource     string `json:"audioEvidenceSource,omitempty"`
	AudioEvidenceError      string `json:"audioEvidenceError,omitempty"`
	VideoSeconds            int64  `json:"videoSeconds,omitempty"`
	ReferenceVideoSeconds   int64  `json:"referenceVideoSeconds,omitempty"`
	SubmissionOutcome       string `json:"submissionOutcome,omitempty"`
	UpstreamSucceeded       bool   `json:"upstreamSucceeded,omitempty"`
	UpstreamFailed          bool   `json:"upstreamFailed,omitempty"`
	ResultPersistenceFailed bool   `json:"resultPersistenceFailed,omitempty"`
	MediaRecovery           bool   `json:"mediaRecovery,omitempty"`
	Delivered               bool   `json:"delivered,omitempty"`
	ProviderSubmitted       bool   `json:"providerSubmitted,omitempty"`
	Summary                 string `json:"summary,omitempty"`
	RecordedAt              string `json:"recordedAt,omitempty"`
}

// WorkflowBillingOutcome 是 workflows 域传给 billing FinalizeTaskOutcomeInTx 的窄结果（不直接依赖 billing 模块类型）。
type WorkflowBillingOutcome struct {
	Status            string
	Reason            string
	Review            bool
	ProviderRequestID string
	Evidence          WorkflowSettlementEvidence
}

func encodeWorkflowEvidence(evidence WorkflowSettlementEvidence) string {
	raw, err := json.Marshal(evidence)
	if err != nil || string(raw) == "null" {
		return ""
	}
	return string(raw)
}
