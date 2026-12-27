package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
)

func TestLogAPICallDoesNotWriteBillingProviderRequestID(t *testing.T) {
	store := testdb.OpenTestDB(t)
	nowText := time.Now().UTC().Format(time.RFC3339)
	if err := store.Exec(`INSERT INTO billing_orders (id, user_id, idempotency_key, request_hash, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"bill-log-1", "u-log", "k-log-1", "h-log-1", "reserved", nowText, nowText).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{})
	now := time.Now()
	if err := svc.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		ID: "log-bill-1", UserID: "u-log", BillingOrderID: "bill-log-1", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "image", Model: "m", Status: logsdto.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		ProviderRequestID: "prov-from-log", CreatedAt: now, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	var providerRequestID string
	if err := store.Raw(`SELECT COALESCE(provider_request_id, '') FROM billing_orders WHERE id = ?`, "bill-log-1").Scan(&providerRequestID).Error; err != nil {
		t.Fatal(err)
	}
	if providerRequestID != "" {
		t.Fatalf("logs must not write billing providerRequestId, got %q", providerRequestID)
	}
}

func TestLogAPICallQuotaCountFailureIsExplicit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{})
	if err := store.Migrator().DropTable(&logsmodel.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	err := svc.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
		ID: "log-quota-fail", UserID: "u-quota", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "image", Status: logsdto.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		CreatedAt: time.Now(), StartedAt: time.Now(),
	})
	if err == nil {
		t.Fatal("quota count failure must propagate")
	}
}
