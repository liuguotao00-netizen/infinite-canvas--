package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// 本文件收敛 bootstrap 需要的 billing 只读查询与账单任务号写回能力。
func GetOrCreateCreditAccount(store *gorm.DB, userID string) (*billingdto.CreditAccount, error) {
	return billingrepository.NewStore(store).GetOrCreateCreditAccount(userID)
}

// GetCreditAccountsByUserIDs 批量只读查询一页用户的个人算力账户，消除管理端用户列表 N+1。
func GetCreditAccountsByUserIDs(store *gorm.DB, userIDs []string) (map[string]*billingdto.CreditAccount, error) {
	return billingrepository.NewStore(store).GetPersonalCreditAccountsByUserIDs(userIDs)
}

func CountCreditLedgerByUser(store *gorm.DB, userID string) (int64, error) {
	return billingrepository.NewStore(store).CountCreditLedgerByUser(userID)
}

func ListUserWalletLedgerEntries(store *gorm.DB, q kernel.Query) ([]billingdto.CreditLedgerEntry, int64, error) {
	return billingrepository.NewStore(store).ListUserWalletLedgerEntries(q)
}

func GetCreditPolicy(store *gorm.DB) (billingdto.CreditPolicy, error) {
	return loadCreditPolicy(store)
}

// ToCreditAccountPublic 把算力账户投影为对外公开 DTO（装配层不得直接访问 billing/repository）。
func ToCreditAccountPublic(account *billingdto.CreditAccount) billingdto.CreditAccountPublic {
	return billingrepository.CreditAccountPublic(account)
}

func GetBillingOrder(store *gorm.DB, id string) (*billingdto.BillingOrder, error) {
	return billingrepository.NewStore(store).GetBillingOrder(id)
}

func GetBillingOrdersByIDs(store *gorm.DB, ids []string) (map[string]*billingdto.BillingOrder, error) {
	return billingrepository.NewStore(store).GetBillingOrdersByIDs(ids)
}

func UpdateBillingOrderTaskID(store *gorm.DB, orderID, taskID string) error {
	return billingrepository.NewStore(store).UpdateBillingOrderTaskID(orderID, taskID)
}

func AnalyticsSettledBillingOrdersPage(store *gorm.DB, filter billingdto.OrderFilter, afterCreatedAt, afterID string, limit int) ([]billingdto.OrderMetric, error) {
	return billingrepository.NewStore(store).AnalyticsSettledBillingOrdersPage(filter, afterCreatedAt, afterID, limit)
}

func TotalCreditBalance(store *gorm.DB) (int64, error) {
	return billingrepository.NewStore(store).TotalCreditBalance()
}

// OpenReconcileBillingOrderIDs 返回仍冻结的账单 ID 只读投影，供 generation 对账扫描组合查询。
func OpenReconcileBillingOrderIDs(db *gorm.DB) *gorm.DB {
	return billingrepository.OpenReconcileBillingOrderIDs(db)
}
