package bootstrap

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	adminsvc "mfncanvas/internal/modules/admin/service"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

type adminDetailUsersAdapter struct {
	store *gorm.DB
	users usersapp.Service
}

func (a adminDetailUsersAdapter) GetUser(userID string) (adminsvc.AdminUserView, bool, error) {
	user, ok, err := userssvc.GetUserByID(a.store, strings.TrimSpace(userID))
	if err != nil || !ok {
		return adminsvc.AdminUserView{}, ok, err
	}
	return adminUserViewFromAccount(userssvc.AuthAccountFromModel(user), nil), true, nil
}

func (a adminDetailUsersAdapter) PublicUserGroup(userID string) (userprincipal.PublicUserGroup, error) {
	user, ok, err := userssvc.GetUserByID(a.store, strings.TrimSpace(userID))
	if err != nil || !ok {
		return userprincipal.PublicUserGroup{}, err
	}
	return a.users.PublicUserGroupForUser(a.store, user)
}

type adminDetailBillingAdapter struct{ store *gorm.DB }

func (a adminDetailBillingAdapter) CreditAccountPublic(userID string) (billingdto.CreditAccountPublic, error) {
	account, err := billingsvc.GetOrCreateCreditAccount(a.store, userID)
	if err != nil {
		return billingdto.CreditAccountPublic{}, err
	}
	return billingsvc.ToCreditAccountPublic(account), nil
}

func (a adminDetailBillingAdapter) CountLedgerByUser(userID string) (int64, error) {
	return billingsvc.CountCreditLedgerByUser(a.store, userID)
}

func (a adminDetailBillingAdapter) ListUserLedger(_ string, query kernel.Query) ([]billingdto.CreditLedgerEntry, int64, error) {
	return billingsvc.ListUserWalletLedgerEntries(a.store, query)
}

type adminDetailStorageAdapter struct {
	storage storagesvc.Service
}

func (a adminDetailStorageAdapter) AccountUsage(userID string, now time.Time) (*storageMod.AccountFileStorageUsage, error) {
	return a.storage.ComputeAccountFileStorageUsage(userID, now, false)
}

func (a adminDetailStorageAdapter) StorageMetrics(userID string, usage *storageMod.AccountFileStorageUsage, now time.Time) (storagesvc.UserStorageMetrics, error) {
	return a.storage.BuildUserStorageMetrics(userID, usage, now)
}

type adminDetailGenerationAdapter struct{ store *gorm.DB }

func (a adminDetailGenerationAdapter) CountUserTasks(userID string) (int64, error) {
	return generationsvc.CountUserTasks(a.store, userID)
}

func (a adminDetailGenerationAdapter) ListUserTasksByTypes(userID string, types []string) ([]generationdto.Task, error) {
	return generationsvc.ListUserTasksByTypes(a.store, userID, types, 50)
}

type adminDetailLogsAdapter struct{ store *gorm.DB }

func (a adminDetailLogsAdapter) CountAPICallLogsByUser(userID string) (int64, error) {
	return logssvc.CountAPICallLogsByUser(a.store, userID)
}

type adminDetailPaymentAdapter struct{ store *gorm.DB }

func (a adminDetailPaymentAdapter) CountPaymentOrdersByUser(userID string) (int64, error) {
	return paymentsvc.CountPaymentOrdersByUser(a.store, userID)
}

type adminDetailAuditAdapter struct{ store *gorm.DB }

func (a adminDetailAuditAdapter) CountAdminAuditByTarget(targetType, targetID string) (int64, error) {
	return audit.CountAdminAuditByTarget(a.store, targetType, targetID)
}

func (a adminDetailAuditAdapter) ListAdminAuditEventsByTarget(ctx context.Context, targetType, targetID string, query audit.ListQuery) (audit.AdminAuditEventList, error) {
	return adminsvc.ListAdminAuditEventsByTarget(ctx, a.store, targetType, targetID, query)
}

func newUserDetailAggregator(store *gorm.DB, usersApp usersapp.Service, storage storagesvc.Service) adminsvc.UserDetailAggregator {
	return adminsvc.NewUserDetailAggregator(adminsvc.UserDetailAggregatorDeps{
		Users:      adminDetailUsersAdapter{store: store, users: usersApp},
		Billing:    adminDetailBillingAdapter{store: store},
		Storage:    adminDetailStorageAdapter{storage: storage},
		Generation: adminDetailGenerationAdapter{store: store},
		Logs:       adminDetailLogsAdapter{store: store},
		Payment:    adminDetailPaymentAdapter{store: store},
		Audit:      adminDetailAuditAdapter{store: store},
	})
}
