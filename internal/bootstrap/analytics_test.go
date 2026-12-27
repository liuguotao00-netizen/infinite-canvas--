package bootstrap

import (
	"context"
	"mfncanvas/internal/testutil/testdb"

	logsrepository "mfncanvas/internal/modules/logs/repository"

	logsdto "mfncanvas/internal/modules/logs/dto"

	generationrepository "mfncanvas/internal/modules/generation/repository"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"

	taskstate "mfncanvas/internal/shared/taskstate"
	"testing"
	"time"
)

func TestAnalyticsTasksAndExtrasFilterByChannel(t *testing.T) {
	store := testdb.OpenTestDB(t)

	now := time.Now().UTC()
	base := now.Add(-time.Minute)
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{ID: "ana-task-ch1", UserID: "ana-user-1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded, Model: "m1", CreatedAt: base}); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{ID: "ana-task-ch2", UserID: "ana-user-2", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded, Model: "m1", CreatedAt: base}); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).CreateRouteAttempt(&generationmodel.RouteAttempt{ID: "ana-attempt-ch1", TaskID: "ana-task-ch1", RouteRun: 1, AttemptNumber: 1, ChannelID: "ch-1", Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).CreateRouteAttempt(&generationmodel.RouteAttempt{ID: "ana-attempt-ch2", TaskID: "ana-task-ch2", RouteRun: 1, AttemptNumber: 1, ChannelID: "ch-2", Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	filter := logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour), ChannelID: "ch-1"}
	tasks, err := generationrepository.NewStore(store).AnalyticsTasksPage(filter, time.Time{}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].UserID != "ana-user-1" {
		t.Fatalf("channel filter should only return ch-1 task, got %+v", tasks)
	}
	extras, _ := newAnalyticsService(store).AnalyticsUserExtras(context.Background(), filter, []string{"ana-user-1", "ana-user-2"})
	if extras["ana-user-1"].AgentMessages != 1 || extras["ana-user-2"].AgentMessages != 0 {
		t.Fatalf("agent messages should follow channel filter, got %+v", extras)
	}
}

func TestAnalyticsAPICallLogsPagePaginates(t *testing.T) {
	store := testdb.OpenTestDB(t)

	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := 0; i < 5; i++ {
		id := "ana-log-page-" + string(rune('a'+i))
		if err := logsrepository.NewStore(store).SaveAPICallLog(logsdto.ApiCallLog{
			ID: id, UserID: "ana-user", Model: "m1", Capability: "image",
			RequestKind: logsdto.ApiCallRequestKindCreate, Status: logsdto.ApiCallStatusSucceeded,
			CreatedAt: base.Add(time.Duration(i) * time.Second), Method: "POST", Path: "/v1/images", Source: "test",
		}); err != nil {
			t.Fatal(err)
		}
	}
	filter := logsdto.AnalyticsFilter{From: base.Add(-time.Hour), To: base.Add(time.Hour)}
	var seen []string
	var afterAt time.Time
	afterID := ""
	for {
		logs, err := logsrepository.NewStore(store).AnalyticsAPICallLogsPage(filter, afterAt, afterID, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(logs) == 0 {
			break
		}
		for _, item := range logs {
			seen = append(seen, item.ID)
		}
		last := logs[len(logs)-1]
		afterAt, afterID = last.CreatedAt, last.ID
		if len(logs) < 2 {
			break
		}
	}
	if len(seen) != 5 {
		t.Fatalf("paged logs = %v, want 5 unique rows", seen)
	}
	for i, id := range seen {
		want := "ana-log-page-" + string(rune('a'+i))
		if id != want {
			t.Fatalf("page order = %v, item %d = %s want %s", seen, i, id, want)
		}
	}
	empty, err := logsrepository.NewStore(store).AnalyticsAPICallLogsPage(filter, time.Time{}, "", 0)
	if err != nil || len(empty) != 0 {
		t.Fatalf("limit=0 = %v err=%v", empty, err)
	}
}

func TestAnalyticsTasksAndOrdersPageStableOrder(t *testing.T) {
	store := testdb.OpenTestDB(t)

	now := time.Now().UTC()
	base := now.Add(-time.Minute)
	for i, id := range []string{"ana-page-a", "ana-page-b", "ana-page-c"} {
		if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{ID: id, UserID: "ana-page-user", Type: "image", Status: taskstate.TaskStatusSucceeded, Model: "m-page", CreatedAt: base.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	filter := logsdto.AnalyticsFilter{From: base.Add(-time.Hour), To: base.Add(time.Hour)}
	var taskIDs []string
	var afterAt time.Time
	afterID := ""
	for {
		tasks, err := generationrepository.NewStore(store).AnalyticsTasksPage(filter, afterAt, afterID, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(tasks) == 0 {
			break
		}
		for _, task := range tasks {
			taskIDs = append(taskIDs, task.ID)
		}
		last := tasks[len(tasks)-1]
		afterAt, afterID = last.CreatedAt, last.ID
		if len(tasks) < 2 {
			break
		}
	}
	if len(taskIDs) != 3 || taskIDs[0] != "ana-page-a" || taskIDs[2] != "ana-page-c" {
		t.Fatalf("paged task order = %v", taskIDs)
	}

	db := store
	var err error
	for i, id := range []string{"ana-order-a", "ana-order-b"} {
		if err := db.Create(&billingmodel.BillingOrder{
			ID: id, UserID: "ana-page-user", IdempotencyKey: id, Status: billingdto.BillingStatusSettled,
			ModelKey: "m-page", ActualAmountMicrocredits: 10, CreatedAt: base.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	orders, err := newAnalyticsService(store).Orders(context.Background(), filter, "", "", 1)
	if err != nil || len(orders) != 1 || orders[0].ID != "ana-order-a" {
		t.Fatalf("order page1 = %+v err=%v", orders, err)
	}
	orders, err = newAnalyticsService(store).Orders(context.Background(), filter, orders[0].CreatedAt, orders[0].ID, 1)
	if err != nil || len(orders) != 1 || orders[0].ID != "ana-order-b" {
		t.Fatalf("order page2 = %+v err=%v", orders, err)
	}
	_ = db.Where("id LIKE ?", "ana-order-%").Delete(&billingmodel.BillingOrder{}).Error
}
