package analytics

import (
	"bytes"
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestAdminAnalyticsCoreErrorPropagates(t *testing.T) {
	svc := Service{
		Tasks: func(logsdto.AnalyticsFilter, time.Time, string, int) ([]generationdto.TaskMetric, error) {
			return nil, errors.New("tasks query failed")
		},
		Balance: func() (int64, error) { return 0, nil },
		Queued:  func() (int64, error) { return 0, nil },
	}
	if _, err := svc.AdminAnalytics(usersdto.Actor{ID: "a", Role: "admin"}, Query{}); err == nil || !strings.Contains(err.Error(), "tasks query failed") {
		t.Fatalf("core query error must propagate, got %v", err)
	}
}

func TestAnalyticsExtrasPartitionErrorsReported(t *testing.T) {
	svc := Service{
		Messages: func([]string, time.Time, time.Time, string) (map[string]int64, error) {
			return nil, errors.New("messages unavailable")
		},
		Days: func([]string, time.Time, time.Time, *time.Location) (map[string]int64, error) {
			return map[string]int64{"u1": 2}, nil
		},
		Assets: func([]string, time.Time, time.Time) (map[string]int64, error) {
			return nil, errors.New("assets unavailable")
		},
		Resources: func([]string, time.Time, time.Time) (map[string]int64, error) {
			return map[string]int64{"u1": 3}, nil
		},
	}
	filter := logsdto.AnalyticsFilter{From: time.Now().Add(-time.Hour), To: time.Now()}
	extras, status := svc.AnalyticsUserExtras(filter, []string{"u1"})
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
		Export: func(_ logsdto.AnalyticsFilter, afterAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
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
	if err := svc.WriteAdminAnalyticsCSV(&buffer, usersdto.Actor{ID: "a", Role: "admin"}, Query{}); err != nil {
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
