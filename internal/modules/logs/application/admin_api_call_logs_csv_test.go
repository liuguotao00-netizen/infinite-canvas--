package application_test

import (
	"bytes"
	"encoding/csv"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	logsdto "mfncanvas/internal/modules/logs/dto"
	"mfncanvas/internal/platform/database"
)

func TestAdminAPICallLogsCSVKeepsBillingColumnsForTenThousandRows(t *testing.T) {
	store := database.OpenTestDB(t)
	const total = 10_000
	now := time.Now().UTC()
	logs := make([]logsdto.ApiCallLog, 0, total)
	orders := make([]billingdto.BillingOrder, 0, total)
	for i := 0; i < total; i++ {
		orderID := "order-csv-" + itoa(i)
		orders = append(orders, billingdto.BillingOrder{
			ID: orderID, UserID: "u-csv", IdempotencyKey: "key-" + itoa(i), ChannelID: "ch-1",
			ModelKey: "m", Capability: "image", Status: billingdto.BillingStatusSettled,
			ReservedAmountMicrocredits: 10, ActualAmountMicrocredits: 20,
			CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339),
		})
		logs = append(logs, logsdto.ApiCallLog{
			ID: "log-csv-" + itoa(i), UserID: "u-csv", BillingOrderID: orderID,
			ChannelID: "ch-1", Model: "m", Capability: "image", RequestKind: logsdto.ApiCallRequestKindCreate,
			Status: logsdto.ApiCallStatusSucceeded, StatusCode: 200, Method: "POST", Path: "/v1/images",
			CreatedAt: now.Add(time.Duration(i) * time.Millisecond), StartedAt: now,
			CreatedAtEpoch: now.Unix(),
		})
	}
	if err := store.CreateInBatches(orders, 10).Error; err != nil {
		t.Fatalf("insert orders: %v", err)
	}
	if err := store.CreateInBatches(logs, 25).Error; err != nil {
		t.Fatalf("insert logs: %v", err)
	}
	svc := logsapp.New(store, logsapp.Deps{
		BillingOrdersByIDs: func(db *gorm.DB, ids []string) (map[string]logsapp.BillingOrderInfo, error) {
			snapshots, err := billingsvc.BillingOrderLogSnapshotsByIDs(db, ids)
			if err != nil {
				return nil, err
			}
			out := make(map[string]logsapp.BillingOrderInfo, len(snapshots))
			for id, item := range snapshots {
				out[id] = logsapp.BillingOrderInfo{
					UserID: item.UserID, ChannelID: item.ChannelID, Status: item.Status,
					ReservedAmountMicrocredits: item.ReservedAmountMicrocredits,
					ActualAmountMicrocredits:   item.ActualAmountMicrocredits,
				}
			}
			return out, nil
		},
	})
	raw, err := svc.AdminAPICallLogsCSV(logsapp.Actor{ID: "admin", Role: "admin"}, logsapp.APICallLogQuery{})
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
