package repository

import (
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
)

func TestAdminModelHealthAggregatesSQLAndWindowFunction(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)

	// 1. 热模型写入 25 条（20 条 24h 内，5 条 3 天前），验证 GROUP BY 统计与窗口函数仅取最新 10 条。
	for i := 0; i < 20; i++ {
		status := logsdto.ApiCallStatusSucceeded
		errMsg := ""
		errCode := ""
		if i == 18 {
			status = logsdto.ApiCallStatusFailed
			errMsg = "upstream rate limit"
			errCode = "rate_limited"
		}
		ts := now.Add(-time.Duration(20-i) * time.Minute)
		row := logsmodel.ApiCallLog{
			ID:             fmt.Sprintf("hot-24h-%02d", i),
			UserID:         "u-1",
			ChannelID:      "ch-1",
			Model:          "hot-model",
			RequestKind:    logsdto.ApiCallRequestKindCreate,
			Capability:     "video",
			Status:         status,
			StatusCode:     200,
			Error:          errMsg,
			ErrorCode:      errCode,
			DurationMs:     int64((i + 1) * 100), // 100..2000ms
			Path:           "/gen",
			Method:         "POST",
			CreatedAt:      ts,
			CreatedAtEpoch: ts.Unix(),
			StartedAt:      ts,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 5; i++ {
		ts := now.Add(-72*time.Hour + time.Duration(i)*time.Minute)
		row := logsmodel.ApiCallLog{
			ID:             fmt.Sprintf("hot-7d-%02d", i),
			UserID:         "u-1",
			ChannelID:      "ch-1",
			Model:          "hot-model",
			RequestKind:    logsdto.ApiCallRequestKindCreate,
			Capability:     "video",
			Status:         logsdto.ApiCallStatusSucceeded,
			StatusCode:     200,
			DurationMs:     5000,
			Path:           "/gen",
			Method:         "POST",
			CreatedAt:      ts,
			CreatedAtEpoch: ts.Unix(),
			StartedAt:      ts,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 2. 冷模型写入 3 条（时间更早，2 天前 1 条 + 24h 内 2 条），验证绝不被热模型挤出。
	coldTimes := []struct {
		id     string
		ts     time.Time
		status logsdto.ApiCallStatus
	}{
		{"cold-1", now.Add(-48 * time.Hour), logsdto.ApiCallStatusFailed},
		{"cold-2", now.Add(-2 * time.Hour), logsdto.ApiCallStatusSucceeded},
		{"cold-3", now.Add(-1 * time.Hour), logsdto.ApiCallStatusSucceeded},
	}
	for _, item := range coldTimes {
		row := logsmodel.ApiCallLog{
			ID:             item.id,
			UserID:         "u-1",
			ChannelID:      "ch-1",
			Model:          "cold-model",
			RequestKind:    logsdto.ApiCallRequestKindCreate,
			Capability:     "image",
			Status:         item.status,
			StatusCode:     200,
			Error:          "cold err",
			ErrorCode:      "bad_gateway",
			DurationMs:     300,
			Path:           "/gen",
			Method:         "POST",
			CreatedAt:      item.ts,
			CreatedAtEpoch: item.ts.Unix(),
			StartedAt:      item.ts,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	filter := logsdto.AdminModelHealthLogFilter{
		From:       now.Add(-7 * 24 * time.Hour),
		To:         now.Add(time.Minute),
		ChannelIDs: []string{"ch-1"},
	}
	aggs, err := store.AdminModelHealthAggregates(filter, now)
	if err != nil {
		t.Fatalf("AdminModelHealthAggregates: %v", err)
	}
	if len(aggs) != 2 {
		t.Fatalf("expected 2 model aggregates, got %d: %#v", len(aggs), aggs)
	}

	// cold-model 排在前面（按 model ASC）
	cold := aggs[0]
	if cold.Model != "cold-model" || cold.Requests24h != 2 || cold.Succeeded24h != 2 || cold.Requests7d != 3 || cold.Succeeded7d != 2 {
		t.Fatalf("unexpected cold aggregate: %#v", cold)
	}
	if len(cold.RecentResults) != 3 || cold.RecentResults[0] != false || cold.RecentResults[1] != true || cold.RecentResults[2] != true {
		t.Fatalf("unexpected cold recent results (want [false true true]): %#v", cold.RecentResults)
	}

	hot := aggs[1]
	if hot.Model != "hot-model" || hot.Requests24h != 20 || hot.Succeeded24h != 19 || hot.Failed24h != 1 || hot.Requests7d != 25 || hot.Succeeded7d != 24 {
		t.Fatalf("unexpected hot aggregate: %#v", hot)
	}
	if len(hot.RecentResults) != 10 {
		t.Fatalf("hot recent results len = %d, want 10", len(hot.RecentResults))
	}
	// i=10..19 中只有 i=18 是 false -> 对应下标 8 为 false，下标 9 为 true（最新）
	if hot.RecentResults[8] != false || hot.RecentResults[9] != true {
		t.Fatalf("hot recent results order mismatch: %#v", hot.RecentResults)
	}
	if hot.LastError != "upstream rate limit" || hot.LastErrorCode != "rate_limited" {
		t.Fatalf("hot last error = %q / %q", hot.LastError, hot.LastErrorCode)
	}
	if hot.P95DurationMs24h != 1900 && hot.P95DurationMs24h != 2000 {
		t.Fatalf("unexpected P95 duration ms: %d", hot.P95DurationMs24h)
	}

	// 验证 7 天按日 SQL 聚合
	daily, err := store.AdminModelHealthDailyAggregates(filter)
	if err != nil {
		t.Fatalf("AdminModelHealthDailyAggregates: %v", err)
	}
	if len(daily) < 3 {
		t.Fatalf("expected >= 3 daily buckets, got %#v", daily)
	}
}
