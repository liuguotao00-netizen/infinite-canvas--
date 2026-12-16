package service

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// TaskSummary 是统一任务的公开读模型。媒体只在 resultJson / outputs，不把结果键摊到根上。
type TaskSummary struct {
	ID                        string                     `json:"id"`
	ProjectID                 string                     `json:"projectId,omitempty"`
	Type                      string                     `json:"type"`
	Status                    model.TaskStatus           `json:"status"`
	Stage                     string                     `json:"stage,omitempty"`
	MediaStage                string                     `json:"mediaStage,omitempty"`
	CanRecoverMedia           bool                       `json:"canRecoverMedia,omitempty"`
	Progress                  int                        `json:"progress"`
	Prompt                    string                     `json:"prompt,omitempty"`
	Operation                 string                     `json:"operation,omitempty"`
	Provider                  string                     `json:"provider,omitempty"`
	Model                     string                     `json:"model,omitempty"`
	ProviderRequestID         string                     `json:"providerRequestId,omitempty"`
	ProviderCancelStatus      model.ProviderCancelStatus `json:"providerCancelStatus,omitempty"`
	ProviderCancelError       string                     `json:"providerCancelError,omitempty"`
	ProviderCancelAttempts    int                        `json:"providerCancelAttempts,omitempty"`
	ProviderCancelRequestedAt *time.Time                 `json:"providerCancelRequestedAt,omitempty"`
	ProviderCancelledAt       *time.Time                 `json:"providerCancelledAt,omitempty"`
	Error                     string                     `json:"error,omitempty"`
	Source                    string                     `json:"source,omitempty"`
	SourceID                  string                     `json:"sourceId,omitempty"`
	Text                      string                     `json:"text,omitempty"`
	ResultJSON                string                     `json:"resultJson,omitempty"`
	ResultState               string                     `json:"resultState,omitempty"`
	Outputs                   []TaskOutputSummary        `json:"outputs,omitempty"`
	Attempts                  int                        `json:"attempts"`
	StartedAt                 *time.Time                 `json:"startedAt,omitempty"`
	CompletedAt               *time.Time                 `json:"completedAt,omitempty"`
	CreatedAt                 time.Time                  `json:"createdAt"`
	UpdatedAt                 time.Time                  `json:"updatedAt"`
	Billing                   *TaskBillingSummary        `json:"billing,omitempty"`
	ClientContext             *TaskClientContext         `json:"clientContext,omitempty"`
}

// TaskOutputSummary 是一条可展示的媒体输出。地址在这里或 resultJson，不在任务根上。
type TaskOutputSummary struct {
	OutputIndex int    `json:"outputIndex"`
	MediaType   string `json:"mediaType"`
	URL         string `json:"url,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
	Bytes       int64  `json:"bytes,omitempty"`
	StorageKey  string `json:"storageKey,omitempty"`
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
	taskResultReady              = "READY"
	taskResultFailedPermanent    = "FAILED_PERMANENT"
	taskSummaryPromptRuneLimit   = 500
)

// TaskSummaryForOutput 把一条任务投影成公开读模型，并带上关联账单。
func TaskSummaryForOutput(task *model.Task) TaskSummary {
	if task == nil {
		return TaskSummary{}
	}
	var order *model.BillingOrder
	if id := strings.TrimSpace(task.BillingOrderID); id != "" {
		loaded, err := repository.GetBillingOrder(id)
		if err == nil {
			order = loaded
		}
	}
	return taskSummaryForOutput(*task, order)
}

// TaskSummariesForOutput 批量投影公开读模型。
func TaskSummariesForOutput(tasks []model.Task) []TaskSummary {
	orders := billingOrdersByID(tasks)
	result := make([]TaskSummary, 0, len(tasks))
	for i := range tasks {
		order := orders[strings.TrimSpace(tasks[i].BillingOrderID)]
		result = append(result, taskSummaryForOutput(tasks[i], order))
	}
	return result
}

func billingOrdersByID(tasks []model.Task) map[string]*model.BillingOrder {
	orders := map[string]*model.BillingOrder{}
	for i := range tasks {
		id := strings.TrimSpace(tasks[i].BillingOrderID)
		if id == "" {
			continue
		}
		if _, ok := orders[id]; ok {
			continue
		}
		order, err := repository.GetBillingOrder(id)
		if err != nil || order == nil {
			continue
		}
		orders[id] = order
	}
	return orders
}

func taskSummaryForOutput(task model.Task, order *model.BillingOrder) TaskSummary {
	input := parseTaskInputMap(task.InputJSON)
	exec := parseTaskExecEnvelope(task.InputJSON)
	result := publicResultMap(task.ResultJSON)
	text := firstNonEmpty(strings.TrimSpace(task.TextDraft), taskResultString(result, "text"))
	outputs := taskOutputsFromResult(task.Type, result)
	summary := TaskSummary{
		ID:                        task.ID,
		ProjectID:                 task.ProjectID,
		Type:                      task.Type,
		Status:                    task.Status,
		Stage:                     task.Stage,
		MediaStage:                task.MediaStage,
		CanRecoverMedia:           strings.TrimSpace(task.MediaRecoveryJSON) != "" && task.Status == model.TaskStatusFailed,
		Progress:                  task.Progress,
		Prompt:                    truncateRunes(task.Prompt, taskSummaryPromptRuneLimit),
		Operation:                 task.Operation,
		Provider:                  task.Provider,
		Model:                     task.Model,
		ProviderRequestID:         task.ProviderRequestID,
		ProviderCancelStatus:      task.ProviderCancelStatus,
		ProviderCancelError:       strings.TrimSpace(task.ProviderCancelError),
		ProviderCancelAttempts:    task.ProviderCancelAttempts,
		ProviderCancelRequestedAt: task.ProviderCancelRequestedAt,
		ProviderCancelledAt:       task.ProviderCancelledAt,
		Source:                    firstNonEmpty(exec.Source, taskInputString(input, "source")),
		SourceID:                  firstNonEmpty(exec.SourceID, taskInputString(input, "sourceId")),
		Text:                      text,
		ResultJSON:                marshalPublicResult(result),
		ResultState:               taskResultState(task.Status, task.Type, text, outputs),
		Outputs:                   outputs,
		Attempts:                  task.Attempts,
		StartedAt:                 task.StartedAt,
		CompletedAt:               task.CompletedAt,
		CreatedAt:                 task.CreatedAt,
		UpdatedAt:                 task.UpdatedAt,
		ClientContext:             taskClientContext(input, exec),
	}
	if task.Status == model.TaskStatusFailed {
		summary.Error = strings.TrimSpace(task.Error)
	}
	if order != nil {
		summary.Billing = taskBillingSummary(*order)
		if summary.ProviderRequestID == "" {
			summary.ProviderRequestID = strings.TrimSpace(order.ProviderRequestID)
		}
	}
	return summary
}

func taskBillingSummary(order model.BillingOrder) *TaskBillingSummary {
	amount := order.AmountMicrocredits
	if amount == 0 {
		amount = order.ReservedAmountMicrocredits
	}
	reserved := order.ReservedAmountMicrocredits
	if reserved == 0 {
		reserved = amount
	}
	summary := &TaskBillingSummary{
		AmountMicrocredits:   amount,
		ReservedMicrocredits: reserved,
		RefundedMicrocredits: order.RefundedAmountMicrocredits,
		Status:               order.Status,
	}
	if order.Status == model.BillingStatusSettled {
		charged := order.ActualAmountMicrocredits
		summary.ChargedMicrocredits = &charged
	}
	return summary
}

func taskClientContext(input map[string]any, exec taskExecEnvelope) *TaskClientContext {
	nodeID := firstNonEmpty(exec.NodeID, taskInputString(input, "nodeId"))
	batchID, batchIndex, batchCount := taskBatchFields(input)
	if nodeID == "" && batchID == "" {
		return nil
	}
	context := &TaskClientContext{NodeID: nodeID}
	if batchID != "" {
		context.BatchID = batchID
		context.BatchIndex = batchIndex
		context.BatchCount = batchCount
	}
	return context
}

func taskInputString(input map[string]any, key string) string {
	if value := taskResultString(input, key); value != "" {
		return value
	}
	metadata, _ := input["metadata"].(map[string]any)
	return taskResultString(metadata, key)
}

func taskBatchFields(input map[string]any) (string, int, int) {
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
	id := taskResultString(item, idKey)
	index, indexOK := taskJSONInt(item[indexKey])
	count, countOK := taskJSONInt(item[countKey])
	if !indexOK || !countOK || !validTaskBatch(id, index, count) {
		return "", 0, 0, false
	}
	return id, index, count, true
}

func validTaskBatch(id string, index, count int) bool {
	id = strings.TrimSpace(id)
	return id != "" && count >= 1 && index >= 0 && index < count
}

func taskResultState(status model.TaskStatus, taskType, text string, outputs []TaskOutputSummary) string {
	switch status {
	case model.TaskStatusFailed:
		return taskResultFailedPermanent
	case model.TaskStatusCancelled:
		return taskResultNotAvailable
	case model.TaskStatusSucceeded:
		if len(outputs) == 0 {
			if strings.TrimSpace(text) != "" || taskType == "canvas_text" {
				return taskResultReady
			}
			return taskResultNotAvailable
		}
		for _, output := range outputs {
			if strings.TrimSpace(output.URL) != "" && strings.TrimSpace(output.StorageKey) == "" {
				return taskResultPendingMaterialize
			}
		}
		return taskResultReady
	default:
		return ""
	}
}

func taskOutputsFromResult(taskType string, result map[string]any) []TaskOutputSummary {
	if len(result) == 0 {
		return nil
	}
	kind := taskOutputMediaType(taskType)
	urls, kindFromURLs := taskResultMediaURLs(result, kind)
	if kindFromURLs != "" {
		kind = kindFromURLs
	}
	if len(urls) == 0 || kind == "" {
		return nil
	}
	mimeType := taskResultString(result, "mimeType")
	storageKey := taskResultString(result, "storageKey")
	size := taskJSONInt64(result["bytes"])
	outputs := make([]TaskOutputSummary, 0, len(urls))
	for index, url := range urls {
		item := TaskOutputSummary{OutputIndex: index, MediaType: kind, URL: url}
		if index == 0 {
			item.MimeType = mimeType
			item.StorageKey = storageKey
			item.Bytes = size
		}
		outputs = append(outputs, item)
	}
	return outputs
}

func taskOutputMediaType(taskType string) string {
	switch {
	case strings.Contains(taskType, "video"):
		return "video"
	case strings.Contains(taskType, "audio"):
		return "audio"
	case strings.Contains(taskType, "image"):
		return "image"
	default:
		return ""
	}
}

func taskResultMediaURLs(result map[string]any, kind string) ([]string, string) {
	if urls := uniqueTaskStrings(taskStringList(result["image_urls"])); len(urls) > 0 {
		return urls, firstNonEmpty(kind, "image")
	}
	if urls := uniqueTaskStrings(taskStringList(result["urls"])); len(urls) > 0 {
		return urls, kind
	}
	if url := taskResultString(result, "url"); url != "" {
		return []string{url}, kind
	}
	for _, candidate := range []struct{ key, media string }{
		{"video_url", "video"},
		{"audio_url", "audio"},
		{"image_url", "image"},
	} {
		if url := taskResultString(result, candidate.key); url != "" {
			return []string{url}, firstNonEmpty(kind, candidate.media)
		}
	}
	return nil, kind
}

func publicResultMap(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var payload any
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return nil
	}
	cleaned, _ := sanitizePublicResultValue(payload).(map[string]any)
	if len(cleaned) == 0 {
		return nil
	}
	return cleaned
}

func marshalPublicResult(result map[string]any) string {
	if len(result) == 0 {
		return ""
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return ""
	}
	return string(raw)
}

func sanitizePublicResultValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		cleaned := make(map[string]any, len(item))
		for key, child := range item {
			if child == nil || publicResultKeyBlocked(key) {
				continue
			}
			cleaned[key] = sanitizePublicResultValue(child)
		}
		return cleaned
	case []any:
		cleaned := make([]any, len(item))
		for i, child := range item {
			cleaned[i] = sanitizePublicResultValue(child)
		}
		return cleaned
	default:
		return value
	}
}

func publicResultKeyBlocked(key string) bool {
	switch key {
	case "task_id", "taskId", "video_id", "videoId", "upstreamTaskId", "requestId", "request_id", "response":
		return true
	default:
		return false
	}
}

func taskResultString(item map[string]any, key string) string {
	if item == nil {
		return ""
	}
	value, _ := item[key].(string)
	return strings.TrimSpace(value)
}

func taskStringList(value any) []string {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			text, _ := item.(string)
			text = strings.TrimSpace(text)
			if text != "" {
				out = append(out, text)
			}
		}
		return out
	case []string:
		out := make([]string, 0, len(items))
		for _, item := range items {
			item = strings.TrimSpace(item)
			if item != "" {
				out = append(out, item)
			}
		}
		return out
	default:
		return nil
	}
}

func uniqueTaskStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func taskJSONInt(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		parsed := int(number)
		return parsed, float64(parsed) == number
	case int:
		return number, true
	case int64:
		parsed := int(number)
		return parsed, int64(parsed) == number
	case json.Number:
		parsed, err := strconv.Atoi(number.String())
		return parsed, err == nil
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(number))
		return parsed, err == nil
	default:
		return 0, false
	}
}

func taskJSONInt64(value any) int64 {
	switch number := value.(type) {
	case float64:
		return int64(number)
	case int:
		return int64(number)
	case int64:
		return number
	case json.Number:
		parsed, err := number.Int64()
		if err != nil {
			return 0
		}
		return parsed
	default:
		return 0
	}
}
