package service

import (
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"

	"gorm.io/gorm"
)

func GetTaskByIdempotency(store *gorm.DB, userID, key string) (*generationdto.Task, bool, error) {
	return generationrepository.NewStore(store).GetTaskByIdempotency(userID, key)
}

func GetTaskByClientTaskID(store *gorm.DB, userID, clientTaskID string) (*generationdto.Task, bool, error) {
	return generationrepository.NewStore(store).GetTaskByClientTaskID(userID, clientTaskID)
}

func ListAgentDrafts(store *gorm.DB, userID string, now time.Time, offset, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ListAgentDrafts(userID, now, offset, limit)
}

func GetAgentDraftForUser(store *gorm.DB, userID, id string) (*generationdto.Task, bool, error) {
	return generationrepository.NewStore(store).GetAgentDraftForUser(userID, id)
}

func PersistProviderSubmitKey(store *gorm.DB, taskID, submitKey string) error {
	return generationrepository.NewStore(store).PersistProviderSubmitKey(taskID, submitKey)
}

// BeginProviderDispatch 在统一任务 worker 发送前以租约 CAS 写入 sending 与提交键。
func BeginProviderDispatch(store *gorm.DB, taskID, owner, submitKey string) error {
	return generationrepository.NewStore(store).BeginProviderDispatch(taskID, owner, submitKey)
}

// MarkProviderDispatchRejected 在上游明确未受理（4xx）后以租约 CAS 把 sending 回退 pending。
func MarkProviderDispatchRejected(store *gorm.DB, taskID, owner, submitKey string) error {
	return generationrepository.NewStore(store).MarkProviderDispatchRejected(taskID, owner, submitKey)
}

// MarkProviderDispatchRejectedUnleased 供无租约上下文按 sending + 原提交键条件回退 pending。
func MarkProviderDispatchRejectedUnleased(store *gorm.DB, taskID, submitKey string) error {
	return generationrepository.NewStore(store).MarkProviderDispatchRejectedUnleased(taskID, submitKey)
}

// UpdateTaskProviderStateForLease 在仍持有租约时更新轮询阶段与上游任务号。
func UpdateTaskProviderStateForLease(store *gorm.DB, taskID, owner, providerRequestID, pollStage string, nextPollAt *time.Time) error {
	return generationrepository.NewStore(store).UpdateTaskProviderStateForLease(taskID, owner, providerRequestID, pollStage, nextPollAt)
}

func ClaimAgentDraftExecution(store *gorm.DB, taskID, owner string, lease time.Duration) (bool, error) {
	return generationrepository.NewStore(store).ClaimAgentDraftExecution(taskID, owner, lease)
}

// ClaimDueWorkflowTasks 在单事务内通过 FOR UPDATE SKIP LOCKED 认领到期工作流任务并推进租约与下次轮询时间。
func ClaimDueWorkflowTasks(store *gorm.DB, owner string, lease, pollInterval time.Duration, now time.Time, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ClaimDueWorkflowTasks(owner, lease, pollInterval, now, limit)
}

func IsTaskUniqueConstraintError(err error) bool {
	return generationrepository.IsUniqueConstraintError(err)
}

func CreateTaskRecord(store *gorm.DB, task *generationdto.Task) error {
	return generationrepository.NewStore(store).CreateTask(task)
}

// CompleteAgentDraftCAS 见 repository.Store.CompleteAgentDraftCAS：草稿终态状态 CAS 写入。
func CompleteAgentDraftCAS(store *gorm.DB, taskID, leaseOwner string, fields map[string]any) error {
	return generationrepository.NewStore(store).CompleteAgentDraftCAS(taskID, leaseOwner, time.Now(), fields)
}
