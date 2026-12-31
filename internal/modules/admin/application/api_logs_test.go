package application_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"testing"
	"time"

	"gorm.io/gorm"

	adminapp "mfncanvas/internal/modules/admin/application"
	billingdto "mfncanvas/internal/modules/billing/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/testutil/testdb"
)

type adminCleanupStructuredRefLookup struct{}

func (adminCleanupStructuredRefLookup) ListReferences(db *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	byID, err := storagesvc.ListStructuredStorageReferencesBatch(db, []string{resourceID})
	if err != nil {
		return nil, err
	}
	return byID[resourceID], nil
}

func (adminCleanupStructuredRefLookup) BlockedResourceIDs(db *gorm.DB, resourceIDs []string) (map[string]bool, error) {
	return storagesvc.BlockedResourceIDsTx(context.Background(), db, resourceIDs, storagedto.StorageBlockingReferenceOwnerTypes(), "", nil)
}

func TestAdminDeleteAPICallLogsReleasesDereferencedResourcesAndKeepsReferenced(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	oldTime := now.AddDate(0, 0, -30)
	userID := "admin-cleanup-u1"

	for _, id := range []string{"admin-res-orphan", "admin-res-canvas", "admin-res-official"} {
		res := &storagedto.Resource{
			ID: id, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "rc08-admin/" + id + ".png", MimeType: "image/png", Size: 512,
			CreatedAt: oldTime, UpdatedAt: oldTime,
		}
		if err := storagerepository.NewStore(db).CreateResource(res); err != nil {
			t.Fatalf("seed resource %s: %v", id, err)
		}
	}
	if err := logsrepository.NewStore(db).SaveAPICallLog(logsdto.ApiCallLog{
		ID:                    "admin-log-expired-1",
		UserID:                userID,
		Path:                  "/v1/images",
		Method:                "POST",
		GenerationContentJSON: `{"references":[{"resourceId":"admin-res-orphan"},{"resourceId":"admin-res-canvas"},{"resourceId":"admin-res-official"}]}`,
		CreatedAt:             oldTime,
		CreatedAtEpoch:        oldTime.Unix(),
	}); err != nil {
		t.Fatalf("seed expired api log: %v", err)
	}
	if err := database.SyncResourceReferencesTx(db, storagedto.ResourceReferenceOwnerCanvasProject, "admin-canvas-1", userID, []string{"admin-res-canvas"}, oldTime); err != nil {
		t.Fatalf("seed canvas ref: %v", err)
	}
	if err := database.SyncResourceReferencesTx(db, storagedto.ResourceReferenceOwnerOfficialAsset, "admin-official-1", userID, []string{"admin-res-official"}, oldTime); err != nil {
		t.Fatalf("seed official asset ref: %v", err)
	}

	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{
		References: adminCleanupStructuredRefLookup{},
		Runtime:    storageMod.NewRuntime(),
	})
	svc := adminapp.NewAPILogs(db, nil, func(ctx context.Context, uid string, resourceIDs []string) error {
		_, err := storageService.ReleaseUnreferencedResources(ctx, uid, resourceIDs)
		return err
	})

	removed, err := svc.AdminDeleteAPICallLogs(context.Background(), userprincipal.Actor{ID: "admin-1", Role: "admin"}, 14)
	if err != nil {
		t.Fatalf("AdminDeleteAPICallLogs failed: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := storagerepository.NewStore(db).GetResource("admin-res-orphan"); err == nil {
		t.Fatal("expected admin-res-orphan to be soft deleted")
	}
	var jobs int64
	if err := db.Table("resource_deletion_jobs").Where("resource_id = ?", "admin-res-orphan").Count(&jobs).Error; err != nil || jobs != 1 {
		t.Fatalf("admin-res-orphan deletion jobs = %d err=%v, want 1", jobs, err)
	}
	for _, keepID := range []string{"admin-res-canvas", "admin-res-official"} {
		if _, err := storagerepository.NewStore(db).GetResource(keepID); err != nil {
			t.Fatalf("expected referenced resource %s to remain ready: %v", keepID, err)
		}
	}
}

func TestAdminAPICallLogsCSVKeepsBillingColumnsForTenThousandRows(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const total = 10_000
	now := time.Now().UTC()
	type billingOrderRow struct {
		ID                         string
		UserID                     string
		IdempotencyKey             string
		ChannelID                  string
		ModelKey                   string
		Capability                 string
		Status                     string
		ReservedAmountMicrocredits int64
		ActualAmountMicrocredits   int64
		CreatedAt                  string
		UpdatedAt                  string
	}
	logStore := logsrepository.NewStore(store)
	orders := make([]billingOrderRow, 0, total)
	for i := 0; i < total; i++ {
		orderID := "order-csv-" + itoa(i)
		orders = append(orders, billingOrderRow{
			ID: orderID, UserID: "u-csv", IdempotencyKey: "key-" + itoa(i), ChannelID: "ch-1",
			ModelKey: "m", Capability: "image", Status: billingdto.BillingStatusSettled,
			ReservedAmountMicrocredits: 10, ActualAmountMicrocredits: 20,
			CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339),
		})
		if err := logStore.SaveAPICallLog(logsdto.ApiCallLog{
			ID: "log-csv-" + itoa(i), UserID: "u-csv", BillingOrderID: orderID,
			ChannelID: "ch-1", Model: "m", Capability: "image", RequestKind: logsdto.ApiCallRequestKindCreate,
			Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200, Method: "POST", Path: "/v1/images",
			CreatedAt: now.Add(time.Duration(i) * time.Millisecond), StartedAt: now,
			CreatedAtEpoch: now.Unix(),
		}); err != nil {
			t.Fatalf("insert log %d: %v", i, err)
		}
	}
	if err := store.Table("billing_orders").CreateInBatches(orders, 10).Error; err != nil {
		t.Fatalf("insert orders: %v", err)
	}
	svc := adminapp.NewAPILogs(store, nil, nil)
	raw, err := svc.AdminAPICallLogsCSV(context.Background(), userprincipal.Actor{ID: "admin", Role: "admin"}, adminapp.APICallLogQuery{})
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != total+1 {
		t.Fatalf("csv rows=%d want %d", len(rows), total+1)
	}
	for index, row := range rows[1:] {
		if len(row) < 17 {
			t.Fatalf("row %d columns=%d", index, len(row))
		}
		if row[14] != "10" || row[15] != "20" || row[16] != "settled" {
			t.Fatalf("row %d billing columns=%v", index, row[14:17])
		}
	}
}

func TestKeywordSearchExcludesBodiesUnlessExplicitAndWindowLimited(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	if err := logsrepository.NewStore(store).SaveAPICallLog(logsdto.ApiCallLog{
		ID: "log-body-1", UserID: "u", Model: "m", RequestBody: `{"prompt":"needle-in-body"}`,
		RequestKind: logsdto.ApiCallRequestKindCreate, Status: logsdto.ApiCallStatusSucceeded,
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	svc := adminapp.NewAPILogs(store, nil, nil)
	admin := userprincipal.Actor{ID: "admin", Role: "admin"}
	shortRange := adminapp.AnalyticsQuery{
		From: now.Format(time.DateOnly),
		To:   now.Format(time.DateOnly),
	}
	page, err := svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: shortRange, Keyword: "needle-in-body", Page: 1, PageSize: 20})
	if err != nil || page.Total != 0 {
		t.Fatalf("默认不得检索报文: total=%v err=%v", page, err)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: shortRange, Keyword: "needle-in-body", SearchBody: true, Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 {
		t.Fatalf("显式 searchBody 应命中: %+v err=%v", page, err)
	}
	longRange := adminapp.AnalyticsQuery{
		From: now.AddDate(0, 0, -29).Format(time.DateOnly),
		To:   now.Format(time.DateOnly),
	}
	_, err = svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: longRange, Keyword: "needle-in-body", SearchBody: true, Page: 1, PageSize: 20})
	if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeInvalidArgument {
		t.Fatalf("超过 7 天窗口应拒绝: %v", err)
	}
}

func TestAdminAPICallLogsKeywordUsesOwnerDirectories(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	if err := store.Exec(`INSERT INTO users (id, username, display_name, role, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"u-kw", "keyword-user", "展示昵称_100%", "user", "active", now.Format(time.RFC3339), now.Format(time.RFC3339)).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(`INSERT INTO model_channels (id, name, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		"ch-kw", "keyword-channel", true, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := logsrepository.NewStore(store).SaveAPICallLog(logsdto.ApiCallLog{
		ID: "log-kw-1", UserID: "u-kw", ChannelID: "ch-kw", Model: "m", Capability: "image",
		RequestKind: logsdto.ApiCallRequestKindCreate, Status: logsdto.ApiCallStatusSucceeded,
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	svc := adminapp.NewAPILogs(store, nil, nil)
	q := adminapp.AnalyticsQuery{From: now.Format(time.DateOnly), To: now.Format(time.DateOnly)}
	admin := userprincipal.Actor{ID: "admin", Role: "admin"}
	page, err := svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: q, Keyword: "keyword-user", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Logs) != 1 || page.Logs[0].ID != "log-kw-1" {
		t.Fatalf("username keyword page=%+v", page)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: q, Keyword: "keyword-channel", Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 {
		t.Fatalf("channel keyword total=%v err=%v", page, err)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: q, Keyword: "展示昵称_100%", Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 {
		t.Fatalf("display_name literal wildcard search failed: page=%+v err=%v", page, err)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: q, Keyword: "%", Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 {
		t.Fatalf("literal percent search failed: page=%+v err=%v", page, err)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), admin, adminapp.APICallLogQuery{AnalyticsQuery: q, Keyword: "keyword_user", Page: 1, PageSize: 20})
	if err != nil || page.Total != 0 {
		t.Fatalf("unescaped underscore wildcard should not match hyphen: page=%+v err=%v", page, err)
	}
	if _, _, err := logsrepository.NewStore(store).QueryAPICallLogs(logsrepository.APICallLogFilter{
		AnalyticsFilter: logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)},
		Keyword:         "keyword-user",
	}); err == nil {
		t.Fatal("keyword search without directory projections must fail")
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
