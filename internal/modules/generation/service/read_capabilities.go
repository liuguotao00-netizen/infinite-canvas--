package service

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	logsdto "mfncanvas/internal/modules/logs/dto"
	"mfncanvas/internal/shared/taskreview"
	"time"

	"gorm.io/gorm"
)

// 本文件收敛 bootstrap 需要的 generation 只读任务查询能力。
func VideoSeconds(store *gorm.DB, taskID, userID string) (int64, error) {
	return generationrepository.NewStore(store).VideoSeconds(taskID, userID)
}

func GetTaskForUser(store *gorm.DB, userID, id string) (*generationdto.Task, bool, error) {
	return generationrepository.NewStore(store).GetTaskForUser(userID, id)
}

func CountUserTasks(store *gorm.DB, userID string) (int64, error) {
	return generationrepository.NewStore(store).CountUserTasks(userID)
}

func SumUserTaskBytes(store *gorm.DB, userID string) (int64, error) {
	return generationrepository.NewStore(store).SumUserTaskBytes(userID)
}

func ListUserTasksByTypes(store *gorm.DB, userID string, types []string, limit int) ([]generationdto.Task, error) {
	return generationrepository.NewStore(store).ListUserTasksByTypes(userID, types, limit)
}

// 运营分析只读分页入口：由 analytics 装配层通过公开 service 能力调用，避免 bootstrap 直接访问仓储。
func AnalyticsTasksPage(store *gorm.DB, filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]generationdto.TaskMetric, error) {
	return generationrepository.NewStore(store).AnalyticsTasksPage(filter, afterCreatedAt, afterID, limit)
}

func CurrentQueuedTaskCount(store *gorm.DB) (int64, error) {
	return generationrepository.NewStore(store).CurrentQueuedTaskCount()
}

func ActivityCounts(store *gorm.DB, ids []string, from, to time.Time, channelID string) (map[string]int64, error) {
	return generationrepository.NewStore(store).ActivityCounts(ids, from, to, channelID)
}

// FailedTaskIDs 返回可组合的只读结算标识投影，供自动退款用例排除已交付结果。
func FailedTaskIDs(db *gorm.DB, undelivered bool) *gorm.DB {
	return generationrepository.FailedTaskIDs(db, undelivered)
}

// LockRefundTask 在原事务内先锁任务，防止交付与退款并发。
func LockRefundTask(tx *gorm.DB, id, userID string) (bool, error) {
	return generationrepository.LockRefundTask(tx, id, userID)
}

// GetBillingReviewSnapshot 读取计费核对所需的任务有界投影，不加锁。
func GetBillingReviewSnapshot(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationrepository.GetBillingReviewSnapshot(tx, taskID)
}

// LockBillingReviewSnapshot 在事务内加锁读取计费核对任务投影。
func LockBillingReviewSnapshot(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationrepository.LockBillingReviewSnapshot(tx, taskID)
}

// LoadBillingReviewSnapshots 按任务 ID 批量读取计费核对投影，禁止全表加载。
func LoadBillingReviewSnapshots(tx *gorm.DB, taskIDs []string) (map[string]taskreview.Snapshot, error) {
	return generationrepository.LoadBillingReviewSnapshots(tx, taskIDs)
}

// ActiveTaskResourceIDsTx 查询候选资源中仍被非终态生成任务引用的资源 ID 集合，用于强删素材前保护在途任务。
func ActiveTaskResourceIDsTx(tx *gorm.DB, userID string, resourceIDs []string) ([]string, error) {
	return generationrepository.ActiveTaskResourceIDsTx(tx, userID, resourceIDs)
}
