package analytics

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
)

var adminActor = usersdto.Actor{ID: "a", Role: "admin"}

func TestWriteAdminAnalyticsCSVFirstQueryFailureWritesNothing(t *testing.T) {
	svc := Service{Export: func(context.Context, logsdto.AnalyticsFilter, time.Time, string, int) ([]logsdto.CallMetric, error) {
		return nil, errors.New("pq: secret relation api_call_logs")
	}}
	var buffer bytes.Buffer
	started := false
	err := svc.WriteAdminAnalyticsCSV(context.Background(), &buffer, adminActor, Query{}, func() { started = true })
	if err == nil || started || buffer.Len() != 0 {
		t.Fatalf("首批查询失败不得写头: err=%v started=%v bytes=%d", err, started, buffer.Len())
	}
	if err := svc.WriteAdminAnalyticsCSV(context.Background(), &buffer, usersdto.Actor{ID: "u", Role: "user"}, Query{}, func() { started = true }); err == nil || started {
		t.Fatalf("非管理员应在写入前被拒绝: %v", err)
	}
}

func TestWriteAdminAnalyticsCSVRowLimitAndCancellation(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	svc := Service{Export: func(_ context.Context, _ logsdto.AnalyticsFilter, _ time.Time, _ string, limit int) ([]logsdto.CallMetric, error) {
		out := make([]logsdto.CallMetric, limit)
		for i := range out {
			out[i] = logsdto.CallMetric{ID: "l" + strconv.Itoa(calls*limit+i), CreatedAt: base, Status: "succeeded"}
		}
		calls++
		return out, nil
	}}
	var buffer bytes.Buffer
	if err := svc.WriteAdminAnalyticsCSV(context.Background(), &buffer, adminActor, Query{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buffer.String(), "已达到单次导出行数上限") {
		t.Fatal("超过上限应追加提示行")
	}
	if rows := strings.Count(buffer.String(), "\n"); rows > analyticsCSVMaxRows+3 {
		t.Fatalf("行数超限: %d", rows)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls = 0
	if err := svc.WriteAdminAnalyticsCSV(ctx, &bytes.Buffer{}, adminActor, Query{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("ctx 取消应中止导出: %v", err)
	}
}

func TestAnalyticsExtrasBatchAndSanitizeErrors(t *testing.T) {
	var sizes []int
	svc := Service{
		Messages: func(_ context.Context, ids []string, _, _ time.Time, _ string) (map[string]int64, error) {
			sizes = append(sizes, len(ids))
			return map[string]int64{ids[0]: 1}, nil
		},
		Days: func(context.Context, []string, time.Time, time.Time, *time.Location) (map[string]int64, error) {
			return nil, nil
		},
		Assets: func(context.Context, []string, time.Time, time.Time) (map[string]int64, error) {
			return nil, errors.New("pq: relation \"assets\" does not exist")
		},
		Resources: func(context.Context, []string, time.Time, time.Time) (map[string]int64, error) { return nil, nil },
	}
	ids := make([]string, 1200)
	for i := range ids {
		ids[i] = "u" + strconv.Itoa(i)
	}
	_, status := svc.AnalyticsUserExtras(context.Background(), logsdto.AnalyticsFilter{From: time.Now().Add(-time.Hour), To: time.Now()}, ids)
	if len(sizes) != 3 || sizes[0] != 500 || sizes[2] != 200 {
		t.Fatalf("应按 500 分批: %v", sizes)
	}
	if status.Assets.Available || strings.Contains(status.Assets.Error, "pq:") || strings.Contains(status.Assets.Error, "relation") {
		t.Fatalf("错误文案必须脱敏: %+v", status.Assets)
	}
}
