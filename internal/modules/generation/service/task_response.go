package service

import (
	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"time"
)

// TaskSummary 是统一任务的公开读模型。媒体只在 resultJson / outputs，不把结果键摊到根上。
type TaskSummary struct {
	ID                        string                         `json:"id"`
	ProjectID                 string                         `json:"projectId,omitempty"`
	Type                      string                         `json:"type"`
	Status                    taskstate.TaskStatus           `json:"status"`
	Stage                     string                         `json:"stage,omitempty"`
	MediaStage                string                         `json:"mediaStage,omitempty"`
	CanRecoverMedia           bool                           `json:"canRecoverMedia,omitempty"`
	Progress                  int                            `json:"progress"`
	Prompt                    string                         `json:"prompt,omitempty"`
	Operation                 string                         `json:"operation,omitempty"`
	Provider                  string                         `json:"provider,omitempty"`
	Model                     string                         `json:"model,omitempty"`
	ProviderRequestID         string                         `json:"providerRequestId,omitempty"`
	ProviderCancelStatus      taskstate.ProviderCancelStatus `json:"providerCancelStatus,omitempty"`
	ProviderCancelError       string                         `json:"providerCancelError,omitempty"`
	ProviderCancelAttempts    int                            `json:"providerCancelAttempts,omitempty"`
	ProviderCancelRequestedAt *time.Time                     `json:"providerCancelRequestedAt,omitempty"`
	ProviderCancelledAt       *time.Time                     `json:"providerCancelledAt,omitempty"`
	Error                     string                         `json:"error,omitempty"`
	Source                    string                         `json:"source,omitempty"`
	SourceID                  string                         `json:"sourceId,omitempty"`
	Text                      string                         `json:"text,omitempty"`
	ResultJSON                string                         `json:"resultJson,omitempty"`
	ResultState               string                         `json:"resultState,omitempty"`
	Outputs                   []TaskOutputSummary            `json:"outputs,omitempty"`
	Attempts                  int                            `json:"attempts"`
	StartedAt                 *time.Time                     `json:"startedAt,omitempty"`
	CompletedAt               *time.Time                     `json:"completedAt,omitempty"`
	CreatedAt                 time.Time                      `json:"createdAt"`
	UpdatedAt                 time.Time                      `json:"updatedAt"`
	Billing                   *TaskBillingSummary            `json:"billing,omitempty"`
	ClientContext             *TaskClientContext             `json:"clientContext,omitempty"`
	TaskFacts                 *TaskFactsSummary              `json:"taskFacts,omitempty"`
}

// TaskFactsSummary 是任务执行事实的安全投影，供 Agent 工具和前端展示重试/诊断信息。
type TaskFactsSummary struct {
	Code              string `json:"code,omitempty"`
	SubmissionOutcome string `json:"submissionOutcome,omitempty"`
	RetryClass        string `json:"retryClass,omitempty"`
	DiagnosticID      string `json:"diagnosticId,omitempty"`
	SafeMessage       string `json:"safeMessage,omitempty"`
	TaskSubmitted     bool   `json:"taskSubmitted"`
	CanRetry          bool   `json:"canRetry"`
}

// TaskOutputSummary 是物化指针；媒体地址与规格只在 resultJson.media[]。
type TaskOutputSummary struct {
	OutputIndex         int    `json:"outputIndex"`
	MediaType           string `json:"mediaType"`
	ProviderArtifactRef string `json:"providerArtifactRef,omitempty"`
	MaterializedAssetId string `json:"materializedAssetId,omitempty"`
}

// TaskClientContext 只暴露画布恢复需要的节点和批次。不含章节、分镜或短剧字段。
type TaskClientContext struct {
	NodeID     string `json:"nodeId,omitempty"`
	BatchID    string `json:"batchId,omitempty"`
	BatchIndex int    `json:"batchIndex,omitempty"`
	BatchCount int    `json:"batchCount,omitempty"`
}

// TaskBillingSummary 是任务列表上的计费摘要。冻结额与实收分列，只有已结算订单才有实收。
type TaskBillingSummary struct {
	AmountMicrocredits   int64  `json:"amountMicrocredits"`
	ReservedMicrocredits int64  `json:"reservedMicrocredits"`
	ChargedMicrocredits  *int64 `json:"chargedMicrocredits,omitempty"`
	RefundedMicrocredits int64  `json:"refundedMicrocredits"`
	Status               string `json:"status"`
}

const (
	taskResultNotAvailable       = "NOT_AVAILABLE"
	taskResultPendingMaterialize = "PENDING_MATERIALIZATION"
	TaskResultReady              = "READY"
	TaskResultFailedPermanent    = "FAILED_PERMANENT"
	TaskSummaryPromptRuneLimit   = 500
)

func TaskInputString(input map[string]any, key string) string {
	if value := TaskResultString(input, key); value != "" {
		return value
	}
	metadata, _ := input["metadata"].(map[string]any)
	return TaskResultString(metadata, key)
}

func TaskBatchFields(input map[string]any) (string, int, int) {
	if id, index, count, ok := taskBatchTriple(input, "batchId", "batchIndex", "batchCount"); ok {
		return id, index, count
	}
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		return "", 0, 0
	}
	if id, index, count, ok := taskBatchTriple(metadata, "batchId", "batchIndex", "batchCount"); ok {
		return id, index, count
	}
	if batch, _ := metadata["batch"].(map[string]any); batch != nil {
		if id, index, count, ok := taskBatchTriple(batch, "id", "index", "count"); ok {
			return id, index, count
		}
	}
	workbench, _ := metadata["workbench"].(map[string]any)
	if workbench == nil {
		return "", 0, 0
	}
	batch, _ := workbench["batch"].(map[string]any)
	if id, index, count, ok := taskBatchTriple(batch, "id", "index", "count"); ok {
		return id, index, count
	}
	return "", 0, 0
}

func taskBatchTriple(item map[string]any, idKey, indexKey, countKey string) (string, int, int, bool) {
	if item == nil {
		return "", 0, 0, false
	}
	id := TaskResultString(item, idKey)
	index, indexOK := TaskJSONInt(item[indexKey])
	count, countOK := TaskJSONInt(item[countKey])
	if !indexOK || !countOK || !validTaskBatch(id, index, count) {
		return "", 0, 0, false
	}
	return id, index, count, true
}

func validTaskBatch(id string, index, count int) bool {
	id = strings.TrimSpace(id)
	return id != "" && count >= 1 && index >= 0 && index < count
}

func TaskResultState(status taskstate.TaskStatus, taskType, text string, outputs []TaskOutputSummary) string {
	switch status {
	case taskstate.TaskStatusFailed:
		return TaskResultFailedPermanent
	case taskstate.TaskStatusCancelled:
		return taskResultNotAvailable
	case taskstate.TaskStatusSucceeded:
		if len(outputs) == 0 {
			if strings.TrimSpace(text) != "" || taskType == "canvas_text" {
				return TaskResultReady
			}
			return taskResultNotAvailable
		}
		for _, output := range outputs {
			if strings.TrimSpace(output.ProviderArtifactRef) == "" {
				return taskResultPendingMaterialize
			}
		}
		return TaskResultReady
	default:
		return ""
	}
}
