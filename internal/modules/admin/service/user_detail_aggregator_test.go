package service

import (
	"context"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

type fakeDetailUsers struct {
	user  AdminUserView
	group userprincipal.PublicUserGroup
}

func (f fakeDetailUsers) GetUser(userID string) (AdminUserView, bool, error) {
	return f.user, f.user.ID != "", nil
}
func (f fakeDetailUsers) PublicUserGroup(userID string) (userprincipal.PublicUserGroup, error) {
	return f.group, nil
}

type fakeDetailBilling struct {
	account    billingdto.CreditAccountPublic
	ledger     []billingdto.CreditLedgerEntry
	ledgerQ    kernel.Query
	ledgerCnt  int64
	countCalls int
}

func (f *fakeDetailBilling) CreditAccountPublic(userID string) (billingdto.CreditAccountPublic, error) {
	return f.account, nil
}
func (f *fakeDetailBilling) CountLedgerByUser(userID string) (int64, error) {
	f.countCalls++
	return 7, nil
}
func (f *fakeDetailBilling) ListUserLedger(userID string, query kernel.Query) ([]billingdto.CreditLedgerEntry, int64, error) {
	f.ledgerQ = query
	return f.ledger, f.ledgerCnt, nil
}

type fakeDetailStorage struct{}

func (fakeDetailStorage) AccountUsage(userID string, now time.Time) (*storageMod.AccountFileStorageUsage, error) {
	return &storageMod.AccountFileStorageUsage{UsedBytes: 100, TotalBytes: 1000}, nil
}
func (fakeDetailStorage) StorageMetrics(userID string, usage *storageMod.AccountFileStorageUsage, now time.Time) (storagesvc.UserStorageMetrics, error) {
	return storagesvc.UserStorageMetrics{File: storagesvc.UserStorageMetricsFile{Label: "资源与附件", Used: 100, Limit: 1000}}, nil
}

type fakeDetailGeneration struct {
	taskTypes [][]string
}

func (f *fakeDetailGeneration) CountUserTasks(userID string) (int64, error) { return 3, nil }
func (f *fakeDetailGeneration) ListUserTasksByTypes(userID string, types []string) ([]generationdto.Task, error) {
	f.taskTypes = append(f.taskTypes, types)
	if len(types) == 1 {
		return []generationdto.Task{{ID: "img-task", Type: types[0]}}, nil
	}
	return []generationdto.Task{{ID: "vid-task", Type: types[0]}}, nil
}

type fakeDetailLogs struct{}

func (fakeDetailLogs) CountAPICallLogsByUser(userID string) (int64, error) { return 4, nil }

type fakeDetailPayment struct{}

func (fakeDetailPayment) CountPaymentOrdersByUser(userID string) (int64, error) { return 2, nil }

type fakeDetailAudit struct{ query audit.ListQuery }

func (f *fakeDetailAudit) CountAdminAuditByTarget(targetType, targetID string) (int64, error) {
	return 5, nil
}
func (f *fakeDetailAudit) ListAdminAuditEventsByTarget(_ context.Context, targetType, targetID string, query audit.ListQuery) (audit.AdminAuditEventList, error) {
	f.query = query
	return audit.AdminAuditEventList{Items: []audit.AdminAuditEvent{{ID: "a1", TargetType: targetType, TargetID: targetID}}, Total: 1}, nil
}

func TestUserDetailAggregatorComposesAndChecksAdmin(t *testing.T) {
	billing := &fakeDetailBilling{account: billingdto.CreditAccountPublic{AvailableMicrocredits: 9}, ledger: []billingdto.CreditLedgerEntry{{ID: "l1"}}, ledgerCnt: 1}
	auditPort := &fakeDetailAudit{}
	gen := &fakeDetailGeneration{}
	agg := NewUserDetailAggregator(UserDetailAggregatorDeps{
		Users: fakeDetailUsers{
			user:  AdminUserView{ID: "u1", Username: "alice", Role: "user"},
			group: userprincipal.PublicUserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 20000},
		},
		Billing: billing, Storage: fakeDetailStorage{}, Generation: gen, Logs: fakeDetailLogs{},
		Payment: fakeDetailPayment{}, Audit: auditPort,
		Now: func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) },
	})
	if _, err := agg.AdminUserDetail(context.Background(), userprincipal.Actor{ID: "u1", Role: "user"}, "u1"); err == nil {
		t.Fatal("non-admin must be forbidden")
	}
	view, err := agg.AdminUserDetail(context.Background(), userprincipal.Actor{ID: "admin", Role: "admin"}, "u1")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if view.User.Username != "alice" {
		t.Fatalf("user = %#v", view.User)
	}
	if view.CreditAccount.AvailableMicrocredits != 9 || view.UserGroup.Code != "vip" {
		t.Fatalf("account/group = %#v / %#v", view.CreditAccount, view.UserGroup)
	}
	if view.Storage == nil || view.Storage.UsedBytes != 100 || view.StorageMetrics.File.Used != 100 {
		t.Fatalf("storage = %#v / %#v", view.Storage, view.StorageMetrics)
	}
	if view.Counts.Ledger != 7 || view.Counts.Tasks != 3 || view.Counts.APICalls != 4 || view.Counts.Audit != 5 || view.Counts.Recharge != 2 {
		t.Fatalf("counts = %#v", view.Counts)
	}
	// 流水自动补 user/account 过滤
	list, err := agg.AdminUserLedger(userprincipal.Actor{ID: "admin", Role: "admin"}, "u1", kernel.Query{Page: 2, PageSize: 10})
	if err != nil || list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("ledger = %#v err=%v", list, err)
	}
	if billing.ledgerQ.UserID != "u1" || billing.ledgerQ.AccountID != "personal:u1" || billing.ledgerQ.Page != 2 {
		t.Fatalf("ledger query = %#v", billing.ledgerQ)
	}
	// 任务按 image/video 分组查询
	tasks, err := agg.AdminUserTasks(userprincipal.Actor{ID: "admin", Role: "admin"}, "u1")
	if err != nil || len(tasks.ImageTasks) != 1 || len(tasks.VideoTasks) != 1 {
		t.Fatalf("tasks = %#v err=%v", tasks, err)
	}
	if len(gen.taskTypes) != 2 || gen.taskTypes[0][0] != "canvas_image" || gen.taskTypes[1][1] != "canvas_video" {
		t.Fatalf("task type queries = %#v", gen.taskTypes)
	}
	events, err := agg.AdminUserAuditEvents(context.Background(), userprincipal.Actor{ID: "admin", Role: "admin"}, "u1", kernel.Query{Keyword: "ban", Page: 1, PageSize: 20})
	if err != nil || events.Total != 1 {
		t.Fatalf("audit events = %#v err=%v", events, err)
	}
	if auditPort.query.Keyword != "ban" {
		t.Fatalf("audit query = %#v", auditPort.query)
	}
}

func TestUserDetailAggregatorMissingUser(t *testing.T) {
	agg := NewUserDetailAggregator(UserDetailAggregatorDeps{Users: fakeDetailUsers{}})
	if _, err := agg.AdminUserDetail(context.Background(), userprincipal.Actor{ID: "admin", Role: "admin"}, "missing"); err == nil {
		t.Fatal("missing user should error")
	}
}
