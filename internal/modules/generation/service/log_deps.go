package service

import (
	"errors"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
)

// TaskLogSnapshot 是日志模块展示任务/媒体信息所需的窄投影。
type TaskLogSnapshot struct {
	ID                  string
	TraceID             string
	RequestID           string
	UserID              string
	Type                string
	Status              string
	MediaStage          string
	Prompt              string
	Operation           string
	Model               string
	ProviderRequestID   string
	BillingOrderID      string
	InputJSON           string
	ResultJSON          string
	ProtocolBindingJSON string
	RouteRun            int
	StartedAt           *time.Time
}

func taskLogSnapshot(task generationdto.Task) TaskLogSnapshot {
	return TaskLogSnapshot{
		ID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, UserID: task.UserID,
		Type: task.Type, Status: string(task.Status), MediaStage: task.MediaStage,
		Prompt: task.Prompt, Operation: task.Operation, Model: task.Model,
		ProviderRequestID: task.ProviderRequestID, BillingOrderID: task.BillingOrderID,
		InputJSON: task.InputJSON, ResultJSON: task.ResultJSON,
		ProtocolBindingJSON: task.ProtocolBindingJSON, RouteRun: task.RouteRun, StartedAt: task.StartedAt,
	}
}

// APICallLogTaskLogSnapshots 批量读取请求日志关联的任务投影。
func APICallLogTaskLogSnapshots(store *gorm.DB, ids []string) ([]TaskLogSnapshot, error) {
	tasks, err := generationrepository.NewStore(store).APICallLogTasks(ids)
	if err != nil {
		return nil, err
	}
	out := make([]TaskLogSnapshot, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, taskLogSnapshot(task))
	}
	return out, nil
}

// TaskLogSnapshotByID 按 ID 读取任务投影；不存在返回 nil。
func TaskLogSnapshotByID(store *gorm.DB, id string) (*TaskLogSnapshot, error) {
	task, err := generationrepository.NewStore(store).GetTask(id)
	if err != nil || task == nil {
		return nil, err
	}
	snapshot := taskLogSnapshot(*task)
	return &snapshot, nil
}

// TaskLogErrorInfo 是任务失败日志补写路径所需的错误分类。
type TaskLogErrorInfo struct {
	Path       string
	ErrorCode  string
	StatusCode int
}

// ClassifyTaskLogError 按错误类型区分预检失败、上游请求未记录或状态未记录。
func ClassifyTaskLogError(taskErr error) TaskLogErrorInfo {
	info := TaskLogErrorInfo{Path: "/task/provider-preflight", ErrorCode: "request_not_sent", StatusCode: 0}
	var httpErr ProtocolHTTPStatusError
	if errors.As(taskErr, &httpErr) {
		info.Path = "/task/provider-request"
		info.ErrorCode = "provider_request_unlogged"
		info.StatusCode = httpErr.StatusCode
	}
	return info
}
