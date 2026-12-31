package model

import "time"

// BridgeJob 表示派发至用户本机设备的受控执行任务（与云端计费 tasks 表物理隔离）。
type BridgeJob struct {
	ID                  string     `gorm:"primaryKey;size:80" json:"id"`
	UserID              string     `gorm:"size:64;not null;uniqueIndex:idx_bridge_job_user_op,priority:1" json:"userId"`
	OperationID         string     `gorm:"size:120;not null;uniqueIndex:idx_bridge_job_user_op,priority:2" json:"operationId"`
	DeviceID            string     `gorm:"size:80;not null;index" json:"deviceId"`
	ProjectID           string     `gorm:"size:80;index" json:"projectId,omitempty"`
	CanvasID            string     `gorm:"size:80;index" json:"canvasId,omitempty"`
	AgentRunID          string     `gorm:"size:80;index" json:"agentRunId,omitempty"`
	Command             string     `gorm:"size:64;not null" json:"command"`
	CapabilityRevision  int64      `gorm:"not null;default:0" json:"capabilityRevision"`
	GrantRevision       int64      `gorm:"not null;default:0" json:"grantRevision"`
	RecoveryClass       string     `gorm:"size:32;not null" json:"recoveryClass"`
	PayloadJSON         string     `gorm:"type:text;not null" json:"-"`
	Summary             string     `gorm:"size:240;not null" json:"summary"`
	CallHash            string     `gorm:"size:64;not null" json:"callHash"`
	TimeoutSec          int        `gorm:"not null;default:60" json:"timeoutSec"`
	ExecutionPhase      string     `gorm:"size:32;not null;index" json:"executionPhase"`
	ReconcileState      string     `gorm:"size:32;not null;index" json:"reconcileState"`
	CancelIntent        string     `gorm:"size:24;not null" json:"cancelIntent"`
	EffectState         string     `gorm:"size:24;not null" json:"effectState"`
	ElevationReason     string     `gorm:"size:64" json:"elevationReason,omitempty"`
	ElevationDetail     string     `gorm:"size:500" json:"elevationDetail,omitempty"`
	ElevationExpiresAt  *time.Time `json:"elevationExpiresAt,omitempty"`
	ActiveAttemptID     string     `gorm:"size:80" json:"activeAttemptId,omitempty"`
	OutputTail          string     `gorm:"type:text" json:"outputTail,omitempty"`
	OutputTruncated     bool       `gorm:"not null;default:false" json:"outputTruncated"`
	ProgressPct         int        `gorm:"not null;default:0" json:"progressPct"`
	ProgressMessage     string     `gorm:"size:240" json:"progressMessage,omitempty"`
	InputArtifactsJSON  string     `gorm:"type:text" json:"-"`
	OutputArtifactsJSON string     `gorm:"type:text" json:"-"`
	ResultJSON          string     `gorm:"type:text" json:"-"`
	ExitCode            *int       `json:"exitCode,omitempty"`
	ErrorReason         string     `gorm:"size:64" json:"errorReason,omitempty"`
	ErrorMessage        string     `gorm:"size:500" json:"errorMessage,omitempty"`
	EventSeq            int64      `gorm:"not null;default:0" json:"eventSeq"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
	CompletedAt         *time.Time `json:"completedAt,omitempty"`
}

func (BridgeJob) TableName() string { return "bridge_jobs" }

// BridgeJobAttempt 追踪单次具体执行尝试、30s 启动许可（StartPermit）与不可变回执摘要。
type BridgeJobAttempt struct {
	ID                 string     `gorm:"primaryKey;size:80" json:"id"`
	JobID              string     `gorm:"size:80;not null;index" json:"jobId"`
	UserID             string     `gorm:"size:64;not null;index" json:"userId"`
	DeviceID           string     `gorm:"size:80;not null;index" json:"deviceId"`
	AttemptGeneration  int        `gorm:"not null" json:"attemptGeneration"`
	ConnectionEpoch    int64      `gorm:"not null;default:0" json:"connectionEpoch"`
	CapabilityRevision int64      `gorm:"not null;default:0" json:"capabilityRevision"`
	GrantRevision      int64      `gorm:"not null;default:0" json:"grantRevision"`
	CallHash           string     `gorm:"size:64;not null" json:"callHash"`
	PreparedNonce      string     `gorm:"size:80" json:"-"`
	BootID             string     `gorm:"size:80" json:"-"`
	DaemonID           string     `gorm:"size:80" json:"-"`
	StartPermitID      string     `gorm:"size:80;index" json:"-"`
	StartAuthorizedAt  *time.Time `json:"startAuthorizedAt,omitempty"`
	StartNotAfter      *time.Time `json:"startNotAfter,omitempty"`
	ExecutionPhase     string     `gorm:"size:32;not null;index" json:"executionPhase"`
	ReconcileState     string     `gorm:"size:32;not null;index" json:"reconcileState"`
	CancelIntent       string     `gorm:"size:24;not null" json:"cancelIntent"`
	EffectState        string     `gorm:"size:24;not null" json:"effectState"`
	ExternalRef        string     `gorm:"size:160" json:"externalRef,omitempty"`
	ReceiptDigest      string     `gorm:"size:64" json:"receiptDigest,omitempty"`
	ReconciledBy       string     `gorm:"size:64" json:"reconciledBy,omitempty"`
	ReconcileNote      string     `gorm:"size:500" json:"reconcileNote,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	FinishedAt         *time.Time `json:"finishedAt,omitempty"`
}

func (BridgeJobAttempt) TableName() string { return "bridge_job_attempts" }

// BridgeControlOutbox 在状态变更同一事务内持久化下行 WSS 控制帧，支持断线补发与多副本唤醒。
type BridgeControlOutbox struct {
	ID             string     `gorm:"primaryKey;size:80" json:"id"`
	DeviceID       string     `gorm:"size:80;not null;index" json:"deviceId"`
	JobID          string     `gorm:"size:80;index" json:"jobId,omitempty"`
	AttemptID      string     `gorm:"size:80;index" json:"attemptId,omitempty"`
	MessageType    string     `gorm:"size:48;not null" json:"messageType"`
	PayloadJSON    string     `gorm:"type:text;not null" json:"payloadJson"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
	Attempts       int        `gorm:"not null;default:0" json:"attempts"`
	CreatedAt      time.Time  `gorm:"index" json:"createdAt"`
}

func (BridgeControlOutbox) TableName() string { return "bridge_control_outboxes" }

// BridgeJobEvent 是按 (job_id, sequence) 复合主键单调追加的本地任务审计与进度事件流。
type BridgeJobEvent struct {
	JobID     string    `gorm:"primaryKey;size:80" json:"jobId"`
	Sequence  int64     `gorm:"primaryKey;autoIncrement:false" json:"sequence"`
	UserID    string    `gorm:"size:64;not null;index" json:"-"`
	AttemptID string    `gorm:"size:80" json:"attemptId,omitempty"`
	EventType string    `gorm:"size:48;not null" json:"eventType"`
	EventJSON string    `gorm:"type:text;not null" json:"eventJson"`
	CreatedAt time.Time `json:"createdAt"`
}

func (BridgeJobEvent) TableName() string { return "bridge_job_events" }
