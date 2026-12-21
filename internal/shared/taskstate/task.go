package taskstate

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

	// WorkflowProviderRunningHub / WorkflowProviderComfyUI 是工作流任务在 tasks.provider 上的持久化标记。
	// 统一生成 worker 不领取这类任务，由 workflows 域负责提交与超时补偿。
	WorkflowProviderRunningHub = "runninghub"
	WorkflowProviderComfyUI    = "comfyui"

	TaskCancellationUserRequest   = "user_request"
	TaskCancellationWorkerContext = "worker_context"
)

// ActiveTaskStatuses 返回统一任务列表 activeOnly 过滤使用的进行中状态集合。
func ActiveTaskStatuses() []TaskStatus {
	return []TaskStatus{TaskStatusQueued, TaskStatusRunning}
}

// IsTaskStatus 判断值是否为统一任务状态机中的合法状态。
func IsTaskStatus(value string) bool {
	switch TaskStatus(value) {
	case TaskStatusQueued, TaskStatusRunning, TaskStatusSucceeded, TaskStatusFailed, TaskStatusCancelled, TaskStatusTextReplay:
		return true
	default:
		return false
	}
}

// WorkflowProviders 返回 tasks.provider 上属于工作流域的任务标记，统一生成 worker 必须跳过它们。
func WorkflowProviders() []string {
	return []string{WorkflowProviderRunningHub, WorkflowProviderComfyUI}
}
