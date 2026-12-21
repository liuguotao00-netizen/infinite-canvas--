package service

import (
	"errors"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
)

type failingBilling struct{}

func (failingBilling) CreditAccountPublic(string) (AdminUserCreditAccount, error) {
	return AdminUserCreditAccount{}, errors.New("credit account unavailable")
}
func (failingBilling) CountLedgerByUser(string) (int64, error) {
	return 0, errors.New("ledger count failed")
}
func (failingBilling) ListUserLedger(string, kernel.Query) ([]AdminLedgerEntry, int64, error) {
	return nil, 0, nil
}

type failingStorage struct{}

func (failingStorage) AccountUsage(string, time.Time) (*AdminUserStorageUsage, error) {
	return nil, errors.New("storage usage failed")
}
func (failingStorage) StorageMetrics(string, *AdminUserStorageUsage, time.Time) (AdminUserStorageMetrics, error) {
	return AdminUserStorageMetrics{}, errors.New("storage metrics failed")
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
		Users:      fakeDetailUsers{user: AdminUserRecord{ID: "u1", Username: "alice", Role: "user"}},
		Billing:    failingBilling{},
		Storage:    failingStorage{},
		Generation: failingGeneration{},
		Audit:      &fakeDetailAudit{},
		Now:        func() time.Time { return time.Now().UTC() },
	})
	// credits 查询失败必须显式返回错误，不能伪装成 0。
	if _, err := agg.AdminUserDetail(usersdto.Actor{ID: "admin", Role: "admin"}, "u1"); err == nil || err.Error() != "credit account unavailable" {
		t.Fatalf("credits error=%v", err)
	}
	// 任务列表失败显式返回错误。
	if _, err := agg.AdminUserTasks(usersdto.Actor{ID: "admin", Role: "admin"}, "u1"); err == nil {
		t.Fatal("expected task list error")
	}

	agg.deps.Billing = &fakeDetailBilling{account: AdminUserCreditAccount{AvailableMicrocredits: 9}}
	view, err := agg.AdminUserDetail(usersdto.Actor{ID: "admin", Role: "admin"}, "u1")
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
