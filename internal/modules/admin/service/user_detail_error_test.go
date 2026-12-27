package service

import (
	"context"
	"errors"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

type failingBilling struct{}

func (failingBilling) CreditAccountPublic(string) (billingdto.CreditAccountPublic, error) {
	return billingdto.CreditAccountPublic{}, errors.New("credit account unavailable")
}
func (failingBilling) CountLedgerByUser(string) (int64, error) {
	return 0, errors.New("ledger count failed")
}
func (failingBilling) ListUserLedger(string, kernel.Query) ([]billingdto.CreditLedgerEntry, int64, error) {
	return nil, 0, nil
}

type failingStorage struct{}

func (failingStorage) AccountUsage(string, time.Time) (*storageMod.AccountFileStorageUsage, error) {
	return nil, errors.New("storage usage failed")
}
func (failingStorage) StorageMetrics(string, *storageMod.AccountFileStorageUsage, time.Time) (storagesvc.UserStorageMetrics, error) {
	return storagesvc.UserStorageMetrics{}, errors.New("storage metrics failed")
}

type failingGeneration struct{}

func (failingGeneration) CountUserTasks(string) (int64, error) {
	return 0, errors.New("task count failed")
}
func (failingGeneration) ListUserTasksByTypes(string, []string) ([]generationdto.Task, error) {
	return nil, errors.New("task list failed")
}

func TestUserDetailAggregatorPropagatesCreditsAndPartitionErrors(t *testing.T) {
	agg := NewUserDetailAggregator(UserDetailAggregatorDeps{
		Users:      fakeDetailUsers{user: AdminUserView{ID: "u1", Username: "alice", Role: "user"}},
		Billing:    failingBilling{},
		Storage:    failingStorage{},
		Generation: failingGeneration{},
		Audit:      &fakeDetailAudit{},
		Now:        func() time.Time { return time.Now().UTC() },
	})
	// credits 查询失败必须显式返回错误，不能伪装成 0。
	if _, err := agg.AdminUserDetail(context.Background(), userprincipal.Actor{ID: "admin", Role: "admin"}, "u1"); err == nil || err.Error() != "credit account unavailable" {
		t.Fatalf("credits error=%v", err)
	}
	// 任务列表失败显式返回错误。
	if _, err := agg.AdminUserTasks(userprincipal.Actor{ID: "admin", Role: "admin"}, "u1"); err == nil {
		t.Fatal("expected task list error")
	}

	agg.deps.Billing = &fakeDetailBilling{account: billingdto.CreditAccountPublic{AvailableMicrocredits: 9}}
	view, err := agg.AdminUserDetail(context.Background(), userprincipal.Actor{ID: "admin", Role: "admin"}, "u1")
	if err != nil {
		t.Fatalf("detail should succeed with partition errors: %v", err)
	}
	if view.Errors.Storage == "" || view.Errors.Tasks == "" {
		t.Fatalf("partition errors not reported: %+v", view.Errors)
	}
	if view.CreditAccount.AvailableMicrocredits != 9 {
		t.Fatalf("credits should still come from account: %+v", view.CreditAccount)
	}
}
