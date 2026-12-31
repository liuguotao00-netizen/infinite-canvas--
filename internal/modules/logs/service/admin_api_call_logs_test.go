package service

import (
	"bytes"
	"encoding/csv"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

func TestEncodeAPICallLogsCSVIncludesChannelKeyMaskedAndFirstTokenMs(t *testing.T) {
	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	settled := int64(200)
	raw := EncodeAPICallLogsCSV([]logsdto.APICallLogView{
		{
			ApiCallLog: logsdto.ApiCallLog{
				ID:               "log-1",
				Model:            "gpt-5",
				Capability:       "text",
				RequestKind:      logsdto.ApiCallRequestKindCreate,
				Status:           logsdto.ApiCallStatusSucceeded,
				StatusCode:       200,
				DurationMs:       1250,
				FirstTokenMs:     320,
				ChannelKeyMasked: "sk-abc...9999",
				Method:           "POST",
				Path:             "/v1/chat/completions",
				StartedAt:        now,
				CreatedAt:        now,
			},
			ChannelName:           "主渠道",
			BillingAvailable:      true,
			BillingReservedAmount: 300,
			BillingSettledAmount:  &settled,
			BillingStatus:         "settled",
		},
	})
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	header, row := rows[0], rows[1]
	// 保持前 17 列账务列位置兼容，同时末尾追加 渠道密钥 与 首字延迟毫秒 两列。
	if row[14] != "300" || row[15] != "200" || row[16] != "settled" {
		t.Fatalf("billing columns shifted unexpectedly: %v", row[14:17])
	}
	n := len(header)
	if header[n-2] != "渠道密钥" || header[n-1] != "首字延迟毫秒" {
		t.Fatalf("unexpected trailing CSV headers: %v", header[n-2:])
	}
	if row[n-2] != "sk-abc...9999" || row[n-1] != "320" {
		t.Fatalf("unexpected trailing CSV values: %v", row[n-2:])
	}
}
