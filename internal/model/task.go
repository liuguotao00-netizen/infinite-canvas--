package model

import (
	"time"

	"gorm.io/gorm"
)

type TaskStatus string
type ProviderCancelStatus string

const (
	TaskStatusQueued     TaskStatus = "queued"
	TaskStatusRunning    TaskStatus = "running"
	TaskStatusSucceeded  TaskStatus = "succeeded"
	TaskStatusFailed     TaskStatus = "failed"
	TaskStatusCancelled  TaskStatus = "cancelled"
	TaskStatusTextReplay TaskStatus = "text_replay"

	ProviderCancelStatusRequested ProviderCancelStatus = "requested"
	ProviderCancelStatusConfirmed ProviderCancelStatus = "confirmed"
	ProviderCancelStatusUncertain ProviderCancelStatus = "uncertain"

	TaskCancellationUserRequest   = "user_request"
	TaskCancellationWorkerContext = "worker_context"
)

// TaskExecutionDiagnostic 记录执行事实，独立于节点展示态。
type TaskExecutionDiagnostic struct {
	Code              string `json:"code"`
	Phase             string `json:"phase"`
	FieldPath         string `json:"fieldPath,omitempty"`
	TaskSubmitted     bool   `json:"taskSubmitted"`
	SubmissionOutcome string `json:"submissionOutcome"`
	RetryClass        string `json:"retryClass"`
	SafeMessage       string `json:"safeMessage"`
	DiagnosticID      string `json:"diagnosticId"`
	WritebackOutcome  string `json:"writebackOutcome,omitempty"`
	WritebackReason   string `json:"writebackReason,omitempty"`
	WritebackNodeID   string `json:"writebackNodeId,omitempty"`
	WritebackMessage  string `json:"writebackMessage,omitempty"`
}

// Task 统一生成任务。图片、音频、文本、视频都写这张表。
type Task struct {
	ExecutionDiagnosticJSON string                   `json:"-" gorm:"type:text"`
	Diagnostic              *TaskExecutionDiagnostic `json:"diagnostic,omitempty" gorm:"-"`
	CancellationSource      string                   `json:"cancellationSource,omitempty" gorm:"size:40"`
	CancellationActorID     string                   `json:"cancellationActorId,omitempty" gorm:"size:36"`
	CancellationRequestedAt *time.Time               `json:"cancellationRequestedAt,omitempty"`
	ID                      string                   `json:"id" gorm:"primaryKey;size:36"`
	TraceID                 string                   `json:"-" gorm:"index;size:96"`
	RequestID               string                   `json:"-" gorm:"index;size:96"`
	UserID                  string                   `json:"userId" gorm:"index;size:36;index:idx_tasks_user_created,priority:1;index:idx_tasks_user_project_created,priority:1"`
	ProjectID               string                   `json:"projectId" gorm:"index;size:80;index:idx_tasks_user_project_created,priority:2"`
	Type                    string                   `json:"type" gorm:"index;size:64"`
	Status                  TaskStatus               `json:"status" gorm:"index;size:24;index:idx_tasks_status_created,priority:1;index:idx_tasks_claim,priority:1;index:idx_tasks_provider_cancel,priority:1"`
	Stage                   string                   `json:"stage" gorm:"size:80"`
	Progress                int                      `json:"progress"`
	Prompt                  string                   `json:"prompt" gorm:"type:text"`
	Operation               string                   `json:"operation" gorm:"size:64"`
	Provider                string                   `json:"provider" gorm:"size:64"`
	Model                   string                   `json:"model" gorm:"size:120"`
	LogicalModelID           string                   `json:"logicalModelId,omitempty" gorm:"size:36;index"`
	LogicalModelRevisionID   string                   `json:"logicalModelRevisionId,omitempty" gorm:"size:36;index"`
	RouteID                 string                   `json:"routeId,omitempty" gorm:"size:36;index"`
	ChannelModelID          string                   `json:"channelModelId,omitempty" gorm:"size:36;index"`
	ProtocolBindingJSON     string                   `json:"-" gorm:"type:text"`
	// RouteRun 只在用户主动重试时递增；worker 租约恢复不应创建新的路由选择世代。
	RouteRun                  int                  `json:"-" gorm:"index"`
	BillingOrderID            string               `json:"billingOrderId,omitempty" gorm:"index;size:36"`
	ProviderRequestID         string               `json:"providerRequestId,omitempty" gorm:"index;size:160"`
	ProviderCancelStatus      ProviderCancelStatus `json:"providerCancelStatus,omitempty" gorm:"index;size:24;index:idx_tasks_provider_cancel,priority:2"`
	ProviderCancelError       string               `json:"providerCancelError,omitempty" gorm:"type:text"`
	ProviderCancelAttempts    int                  `json:"providerCancelAttempts,omitempty"`
	ProviderCancelRequestedAt *time.Time           `json:"providerCancelRequestedAt,omitempty"`
	ProviderCancelledAt       *time.Time           `json:"providerCancelledAt,omitempty"`
	ProviderCancelNextCheckAt *time.Time           `json:"providerCancelNextCheckAt,omitempty" gorm:"index:idx_tasks_provider_cancel,priority:3"`
	PollStage                 string               `json:"pollStage,omitempty" gorm:"size:32"`
	NextPollAt                *time.Time           `json:"nextPollAt,omitempty" gorm:"index"`
	LeaseOwner                string               `json:"-" gorm:"index;size:120"`
	LeaseExpiresAt            *time.Time           `json:"-" gorm:"index;index:idx_tasks_claim,priority:2"`
	InputJSON                 string               `json:"inputJson" gorm:"type:text"`
	ResultJSON                string               `json:"resultJson" gorm:"type:text"`
	MediaRecoveryJSON         string               `json:"-" gorm:"type:text"`
	MediaStage                string               `json:"mediaStage,omitempty" gorm:"size:24"`
	CanRecoverMedia           bool                 `json:"canRecoverMedia,omitempty" gorm:"-"`
	TextDraft                 string               `json:"textDraft,omitempty" gorm:"type:text"`
	Error                     string               `json:"error" gorm:"type:text"`
	Attempts                  int                  `json:"attempts"`
	StartedAt                 *time.Time           `json:"startedAt"`
	CompletedAt               *time.Time           `json:"completedAt"`
	CreatedAt                 time.Time            `json:"createdAt" gorm:"index:idx_tasks_user_created,priority:2;index:idx_tasks_status_created,priority:2;index:idx_tasks_claim,priority:3;index:idx_tasks_user_project_created,priority:3"`
	CreatedAtEpoch            int64                `json:"-" gorm:"index:idx_tasks_created_epoch"`
	UpdatedAt                 time.Time            `json:"updatedAt"`
	StorageBytes              int64                `json:"-" gorm:"not null;default:0;index:idx_tasks_user_storage,priority:2"`
}

func (t *Task) BeforeCreate(tx *gorm.DB) error {
	if t.CreatedAtEpoch == 0 {
		if t.CreatedAt.IsZero() {
			t.CreatedAtEpoch = time.Now().Unix()
		} else {
			t.CreatedAtEpoch = t.CreatedAt.Unix()
		}
	}
	t.syncCountedStorageBytes()
	return nil
}

func (t *Task) BeforeSave(tx *gorm.DB) error {
	t.syncCountedStorageBytes()
	return nil
}

// RouteAttempt 记录一次供应线路尝试；失败换路时追加，不改写既有快照。
type RouteAttempt struct {
	ID                  string     `json:"id" gorm:"primaryKey;size:36"`
	TaskID              string     `json:"taskId" gorm:"size:36;index;uniqueIndex:idx_route_attempt_run_number,priority:1"`
	RouteRun            int        `json:"routeRun" gorm:"index;uniqueIndex:idx_route_attempt_run_number,priority:2"`
	AttemptNumber       int        `json:"attemptNumber" gorm:"uniqueIndex:idx_route_attempt_run_number,priority:3"`
	RouteID             string     `json:"routeId" gorm:"size:36;index"`
	ChannelModelID      string     `json:"channelModelId" gorm:"size:36;index"`
	ChannelID           string     `json:"channelId" gorm:"size:36;index"`
	Status              string     `json:"status" gorm:"size:32;index"`
	DispatchState       string     `json:"dispatchState" gorm:"size:32;index"`
	ProviderRequestID   string     `json:"providerRequestId" gorm:"size:160;index"`
	ProtocolBindingJSON string     `json:"-" gorm:"type:text"`
	FailureCode         string     `json:"failureCode" gorm:"size:80"`
	FailureMessage      string     `json:"failureMessage" gorm:"size:1000"`
	StartedAt           time.Time  `json:"startedAt"`
	CompletedAt         *time.Time `json:"completedAt"`
}

// TaskLog 任务执行日志行。
type TaskLog struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	UserID    string    `json:"userId" gorm:"index;size:36"`
	TaskID    string    `json:"taskId" gorm:"index;size:36"`
	Level     string    `json:"level" gorm:"size:24"`
	Message   string    `json:"message"`
	Payload   string    `json:"payload" gorm:"type:text"`
	CreatedAt time.Time `json:"createdAt"`
}
