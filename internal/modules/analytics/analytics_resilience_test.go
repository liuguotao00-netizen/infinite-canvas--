package analytics

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestAdminAnalyticsCoreErrorPropagates(t *testing.T) {
	svc := Service{
		Tasks: func(context.Context, logsdto.AnalyticsFilter, time.Time, string, int) ([]generationdto.TaskMetric, error) {
			return nil, errors.New("tasks query failed")
		},
		Balance: func(context.Context) (int64, error) { return 0, nil },
		Queued:  func(context.Context) (int64, error) { return 0, nil },
	}
	if _, err := svc.AdminAnalytics(context.Background(), usersdto.Actor{ID: "a", Role: "admin"}, Query{}); err == nil || !strings.Contains(err.Error(), "tasks query failed") {
		t.Fatalf("core query error must propagate, got %v", err)
	}
}

func TestAnalyticsExtrasPartitionErrorsReported(t *testing.T) {
	svc := Service{
		Messages: func(context.Context, []string, time.Time, time.Time, string) (map[string]int64, error) {
			return nil, errors.New("messages unavailable")
		},
		Days: func(context.Context, []string, time.Time, time.Time, *time.Location) (map[string]int64, error) {
			return map[string]int64{"u1": 2}, nil
		},
		Assets: func(context.Context, []string, time.Time, time.Time) (map[string]int64, error) {
			return nil, errors.New("assets unavailable")
		},
		Resources: func(context.Context, []string, time.Time, time.Time) (map[string]int64, error) {
			return map[string]int64{"u1": 3}, nil
		},
	}
	filter := logsdto.AnalyticsFilter{From: time.Now().Add(-time.Hour), To: time.Now()}
	extras, status := svc.AnalyticsUserExtras(context.Background(), filter, []string{"u1"})
	if status.AgentMessages.Available || status.AgentMessages.Error == "" {
		t.Fatalf("agent messages status=%+v", status.AgentMessages)
	}
	if status.Assets.Available || status.Assets.Error == "" {
		t.Fatalf("assets status=%+v", status.Assets)
	}
	if !status.CanvasDays.Available || !status.Resources.Available {
		t.Fatalf("healthy partitions should stay available: %+v", status)
	}
	if extras["u1"].CanvasDays != 2 || extras["u1"].Resources != 3 {
		t.Fatalf("healthy partition values=%+v", extras["u1"])
	}
}

func TestWriteAdminAnalyticsCSVStreamsBatches(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []logsdto.CallMetric{
		{ID: "l1", UserID: "u1", KindLabel: "模型生成", Status: "succeeded", CreatedAt: base},
		{ID: "l2", UserID: "u1", KindLabel: "模型生成", Status: "failed", Error: "timeout", CreatedAt: base.Add(time.Second)},
	}
	svc := Service{
		Export: func(_ context.Context, _ logsdto.AnalyticsFilter, afterAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
			out := []logsdto.CallMetric{}
			for _, row := range rows {
				if afterID == "" || row.ID > afterID {
					out = append(out, row)
				}
			}
			if len(out) > limit {
				out = out[:limit]
			}
			return out, nil
		},
	}
	var buffer bytes.Buffer
	if err := svc.WriteAdminAnalyticsCSV(context.Background(), &buffer, usersdto.Actor{ID: "a", Role: "admin"}, Query{}, nil); err != nil {
		t.Fatal(err)
	}
	raw := bytes.TrimPrefix(buffer.Bytes(), []byte("\xEF\xBB\xBF"))
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[1][0] != base.Format(time.RFC3339) {
		t.Fatalf("csv records=%v", records)
	}
}

// TestAnalyticsExtrasMultiBatchFailureLeavesNoPartialData 验证超过 500 用户分批拉取时，
// 若第 1 批成功而第 2 批失败，失败分区返回 available=false 且绝不将第 1 批局部值混入返回结果。
func TestAnalyticsExtrasMultiBatchFailureLeavesNoPartialData(t *testing.T) {
	userIDs := make([]string, 600)
	for i := range userIDs {
		userIDs[i] = fmt.Sprintf("u-%04d", i)
	}
	batchCalls := 0
	svc := Service{
		Messages: func(_ context.Context, batch []string, _, _ time.Time, _ string) (map[string]int64, error) {
			batchCalls++
			if batchCalls == 1 {
				out := make(map[string]int64, len(batch))
				for _, id := range batch {
					out[id] = 42
				}
				return out, nil
			}
			return nil, errors.New("second batch db timeout")
		},
		Days: func(_ context.Context, batch []string, _, _ time.Time, _ *time.Location) (map[string]int64, error) {
			out := make(map[string]int64, len(batch))
			for _, id := range batch {
				out[id] = 7
			}
			return out, nil
		},
		Assets: func(_ context.Context, batch []string, _, _ time.Time) (map[string]int64, error) {
			return map[string]int64{}, nil
		},
		Resources: func(_ context.Context, batch []string, _, _ time.Time) (map[string]int64, error) {
			return map[string]int64{}, nil
		},
	}
	filter := logsdto.AnalyticsFilter{From: time.Now().Add(-time.Hour), To: time.Now()}
	extras, status := svc.AnalyticsUserExtras(context.Background(), filter, userIDs)
	if batchCalls != 2 {
		t.Fatalf("expected 2 batch calls, got %d", batchCalls)
	}
	if status.AgentMessages.Available || status.AgentMessages.Error == "" {
		t.Fatalf("failed partition must report available=false: %+v", status.AgentMessages)
	}
	if !status.CanvasDays.Available {
		t.Fatalf("healthy partition must remain available: %+v", status.CanvasDays)
	}
	for _, id := range userIDs {
		if extras[id].AgentMessages != 0 {
			t.Fatalf("partial batch data leaked for %s: got AgentMessages=%d want 0", id, extras[id].AgentMessages)
		}
		if extras[id].CanvasDays != 7 {
			t.Fatalf("healthy partition value missing for %s: got CanvasDays=%d want 7", id, extras[id].CanvasDays)
		}
	}
}
