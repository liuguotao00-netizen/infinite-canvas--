package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// IsWorkflowTaskStateConflict 供 workflows 域在不导入 generation/repository 的前提下判断状态冲突。
func IsWorkflowTaskStateConflict(err error) bool {
	return errors.Is(err, generationrepository.ErrTaskStateConflict)
}

// WorkflowTaskRecord 是工作流编排所需的任务记录窄投影（只读；写入必须走显式字段 patch/CAS）。
type WorkflowTaskRecord struct {
	ID                     string
	TraceID                string
	RequestID              string
	UserID                 string
	IdempotencyKey         string
	RequestHash            string
	ClientTaskID           string
	ExecutionKind          string
	ProviderSubmitKey      string
	ProjectID              string
	Type                   string
	Status                 string
	Stage                  string
	Prompt                 string
	Operation              string
	Provider               string
	Model                  string
	ProviderRequestID      string
	ProviderDispatchState  string
	PollStage              string
	BillingOrderID         string
	InputJSON              string
	WorkflowPlanJSON       string
	ResultJSON             string
	SettlementEvidenceJSON string
	Error                  string
	Progress               int
	RouteRun               int
	StartedAt              *time.Time
	CreatedAt              time.Time
}

// PreparedWorkflowCursor 是预建任务补偿扫描的 (created_at,id) 游标。
type PreparedWorkflowCursor struct {
	CreatedAt time.Time
	ID        string
}

func workflowTaskRecord(task generationdto.Task) WorkflowTaskRecord {
	return WorkflowTaskRecord{
		ID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, UserID: task.UserID,
		IdempotencyKey: task.IdempotencyKey, RequestHash: task.RequestHash, ClientTaskID: task.ClientTaskID,
		ExecutionKind: task.ExecutionKind, ProviderSubmitKey: task.ProviderSubmitKey,
		ProjectID: task.ProjectID, Type: task.Type, Status: string(task.Status), Stage: task.Stage,
		Prompt: task.Prompt, Operation: task.Operation, Provider: task.Provider, Model: task.Model,
		ProviderRequestID: task.ProviderRequestID, ProviderDispatchState: task.ProviderDispatchState, PollStage: task.PollStage, BillingOrderID: task.BillingOrderID,
		InputJSON: task.InputJSON, WorkflowPlanJSON: task.WorkflowPlanJSON, ResultJSON: task.ResultJSON,
		SettlementEvidenceJSON: task.SettlementEvidenceJSON, Error: task.Error,
		Progress: task.Progress, RouteRun: task.RouteRun, StartedAt: task.StartedAt, CreatedAt: task.CreatedAt,
	}
}

func workflowTaskModel(record WorkflowTaskRecord) generationdto.Task {
	return generationdto.Task{
		ID: record.ID, TraceID: record.TraceID, RequestID: record.RequestID, UserID: record.UserID,
		IdempotencyKey: record.IdempotencyKey, RequestHash: record.RequestHash, ClientTaskID: record.ClientTaskID,
		ExecutionKind: record.ExecutionKind, ProviderSubmitKey: record.ProviderSubmitKey,
		ProjectID: record.ProjectID, Type: record.Type, Status: taskstate.TaskStatus(record.Status), Stage: record.Stage,
		Prompt: record.Prompt, Operation: record.Operation, Provider: record.Provider, Model: record.Model,
		ProviderRequestID: record.ProviderRequestID, ProviderDispatchState: record.ProviderDispatchState, PollStage: record.PollStage, BillingOrderID: record.BillingOrderID,
		InputJSON: record.InputJSON, WorkflowPlanJSON: record.WorkflowPlanJSON, ResultJSON: record.ResultJSON,
		SettlementEvidenceJSON: record.SettlementEvidenceJSON, Error: record.Error,
		Progress: record.Progress, RouteRun: record.RouteRun, StartedAt: record.StartedAt, CreatedAt: record.CreatedAt,
	}
}

// GetWorkflowTaskRecordByID 读取任务记录投影。
func GetWorkflowTaskRecordByID(store *gorm.DB, taskID string) (*WorkflowTaskRecord, error) {
	task, err := generationrepository.NewStore(store).GetTask(taskID)
	if err != nil || task == nil {
		return nil, err
	}
	record := workflowTaskRecord(*task)
	return &record, nil
}

// GetWorkflowTaskRecordForUser 读取归属指定用户的任务记录投影。
func GetWorkflowTaskRecordForUser(store *gorm.DB, userID, taskID string) (*WorkflowTaskRecord, bool, error) {
	task, found, err := generationrepository.NewStore(store).GetTaskForUser(userID, taskID)
	if err != nil || !found || task == nil {
		return nil, found, err
	}
	record := workflowTaskRecord(*task)
	return &record, true, nil
}

// CreateWorkflowTaskRecord 创建统一任务记录（含不可变工作流计划 JSON）。
func CreateWorkflowTaskRecord(store *gorm.DB, record WorkflowTaskRecord) error {
	task := workflowTaskModel(record)
	return generationrepository.NewStore(store).CreateTask(&task)
}

// UpdateWorkflowTaskFields 只更新指定字段并带预期状态 CAS，禁止窄投影整行 Save 覆盖未投影字段。
func UpdateWorkflowTaskFields(store *gorm.DB, taskID, userID, expectedStatus string, fields map[string]any) error {
	return generationrepository.NewStore(store).UpdateWorkflowTaskFields(store, taskID, userID, expectedStatus, fields)
}

// BeginWorkflowProviderDispatch 在工作流提交上游前以严格一次性 CAS 持久化 submitKey 与 sending。
// 仅允许 queued + 空上游 ID + 未发送（空/pending）通过；状态冲突或写库失败必须中止提交。
func BeginWorkflowProviderDispatch(store *gorm.DB, taskID, submitKey string) error {
	return generationrepository.NewStore(store).BeginWorkflowProviderDispatch(taskID, submitKey)
}

// MarkWorkflowTaskRunning 以 queued + 空上游 ID 条件 CAS 写入 RunningHub 上游任务 ID。
func MarkWorkflowTaskRunning(store *gorm.DB, taskID, userID, upstreamID string) error {
	return generationrepository.NewStore(store).MarkWorkflowTaskRunning(taskID, userID, upstreamID)
}

// CompleteWorkflowTaskInTx 在外部事务内写工作流任务终态并返回完成后的任务投影。
// dispatchState 非空时与终态同事务写入 provider_dispatch_state。
func CompleteWorkflowTaskInTx(tx *gorm.DB, taskID, status, resultJSON, failure, evidenceJSON, dispatchState string) (*WorkflowTaskRecord, bool, error) {
	task, changed, err := generationrepository.NewStore(tx).CompleteWorkflowTaskInTx(tx, taskID, status, resultJSON, failure, evidenceJSON, dispatchState)
	if err != nil || !changed || task == nil {
		return nil, changed, err
	}
	record := workflowTaskRecord(*task)
	return &record, true, nil
}

// CompletePreparedWorkflowTaskFailedInTx 仅在仍为 queued 且无上游任务 ID 时写预建补偿失败终态。
// build 在行锁内基于最新任务投影（含 provider_dispatch_state）决定失败文案与证据快照。
func CompletePreparedWorkflowTaskFailedInTx(tx *gorm.DB, taskID string, build func(WorkflowTaskRecord) (failure, evidenceJSON string)) (*WorkflowTaskRecord, bool, error) {
	task, changed, err := generationrepository.NewStore(tx).CompletePreparedWorkflowTaskFailedInTx(tx, taskID, func(task generationdto.Task) (string, string) {
		return build(workflowTaskRecord(task))
	})
	if err != nil || !changed || task == nil {
		return nil, changed, err
	}
	record := workflowTaskRecord(*task)
	return &record, true, nil
}

// ListRecoverablePreparedWorkflowTasks 返回 SQL 层已排除 Bridge 请求的预建超时任务（按游标翻页）。
// bridgeTaskIDs 由 workflows 注入，generation 不直读 comfy_bridge_requests。
func ListRecoverablePreparedWorkflowTasks(store *gorm.DB, bridgeTaskIDs *gorm.DB, createdBefore time.Time, cursor *PreparedWorkflowCursor, limit int) ([]WorkflowTaskRecord, error) {
	var afterCreated time.Time
	afterID := ""
	if cursor != nil {
		afterCreated, afterID = cursor.CreatedAt, cursor.ID
	}
	rows, err := generationrepository.NewStore(store).ListRecoverablePreparedWorkflowTasks(bridgeTaskIDs, createdBefore, afterCreated, afterID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowTaskRecord, 0, len(rows))
	for i := range rows {
		out = append(out, workflowTaskRecord(rows[i]))
	}
	return out, nil
}

// TaskUpstreamBody 从任务结果 JSON 中提取上游响应正文。
func TaskUpstreamBody(record *WorkflowTaskRecord) string {
	if record == nil {
		return ""
	}
	raw := strings.TrimSpace(record.ResultJSON)
	if raw == "" {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload == nil {
		return raw
	}
	if resp, ok := payload["response"]; ok && resp != nil {
		switch typed := resp.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		default:
			encoded, err := json.Marshal(typed)
			if err == nil && len(encoded) > 0 && string(encoded) != "null" {
				return string(encoded)
			}
		}
	}
	return raw
}
