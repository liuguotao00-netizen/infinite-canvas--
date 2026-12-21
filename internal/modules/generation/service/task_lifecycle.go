package service

import (
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"

	"gorm.io/gorm"
)

func GetVisibleTaskForUser(store *gorm.DB, userID, id string) (*generationdto.Task, bool, error) {
	return generationrepository.NewStore(store).GetVisibleTaskForUser(userID, id)
}

func GetTaskByIdempotency(store *gorm.DB, userID, key string) (*generationdto.Task, bool, error) {
	return generationrepository.NewStore(store).GetTaskByIdempotency(userID, key)
}

func GetTaskByClientTaskID(store *gorm.DB, userID, clientTaskID string) (*generationdto.Task, bool, error) {
	return generationrepository.NewStore(store).GetTaskByClientTaskID(userID, clientTaskID)
}

func HideTaskForUser(store *gorm.DB, userID, id string) error {
	return generationrepository.NewStore(store).HideTaskForUser(userID, id)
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

func ClaimAgentDraftExecution(store *gorm.DB, taskID, owner string, lease time.Duration) (bool, error) {
	return generationrepository.NewStore(store).ClaimAgentDraftExecution(taskID, owner, lease)
}

func PurgeTaskContent(store *gorm.DB, taskID string, now time.Time) error {
	return generationrepository.NewStore(store).PurgeTaskContent(taskID, now)
}

func ListDueWorkflowTasks(store *gorm.DB, now time.Time, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ListDueWorkflowTasks(now, limit)
}

func ListExpiredDraftContents(store *gorm.DB, now time.Time, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ListExpiredDraftContents(now, limit)
}

func ListPurgeableHiddenTasks(store *gorm.DB, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ListPurgeableHiddenTasks(limit)
}

func ListStaleAgentDrafts(store *gorm.DB, now time.Time, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ListStaleAgentDrafts(now, limit)
}

func SaveTaskCleanupDiagnostic(store *gorm.DB, taskID, diagnosticJSON string) error {
	return generationrepository.NewStore(store).SaveTaskCleanupDiagnostic(taskID, diagnosticJSON)
}

func ListPendingTaskResourceCleanup(store *gorm.DB, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ListPendingTaskResourceCleanup(limit)
}

func VisibleHistoryReferencesResource(store *gorm.DB, resourceID string) (bool, error) {
	return generationrepository.NewStore(store).VisibleHistoryReferencesResource(resourceID)
}

func IsTaskUniqueConstraintError(err error) bool {
	return generationrepository.IsUniqueConstraintError(err)
}

func CreateTaskRecord(store *gorm.DB, task *generationdto.Task) error {
	return generationrepository.NewStore(store).CreateTask(task)
}

func UpdateTaskFields(store *gorm.DB, taskID string, fields map[string]any) error {
	return generationrepository.NewStore(store).UpdateTaskFields(taskID, fields)
}
