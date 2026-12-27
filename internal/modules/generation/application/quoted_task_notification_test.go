package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationsvc "mfncanvas/internal/modules/generation/service"
)

// 验证外层事务的通知时点。工作流执行端使用本包的隔离夹具，绝不向供应商提交。
func TestQuotedTaskCommitNotificationAndReplay(t *testing.T) {
	db := testdb.OpenTestDB(t)
	submits, reserved := 0, 0
	svc := idempotentWorkflowCreateService(t, db, &submits, &reserved)
	actor := Actor{ID: "u1", Role: "user"}
	req := generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "事务测试", Source: "agent", SourceID: "project", NodeID: "node",
		ClientTaskID: "client-notification", IdempotencyKey: "notify-once",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1"}},
	}
	ctx := t.Context()
	price, err := svc.QuoteTask(ctx, actor, cloneCreateTaskRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	original := svc.deps.Workflows.PrepareWorkflow
	fault := errors.New("任务写入后注入失败")
	inject := true
	svc.deps.Workflows.PrepareWorkflow = func(tx *gorm.DB, ctx context.Context, user Actor, channel channelsdto.ChannelRuntime, model ChannelModel, entry WorkflowEntry, input WorkflowRunInput, order string, credits float64) (WorkflowPreparation, error) {
		prepared, err := original(tx, ctx, user, channel, model, entry, input, order, credits)
		if err == nil && inject {
			return WorkflowPreparation{}, fault
		}
		return prepared, err
	}
	count := func() int64 {
		t.Helper()
		var n int64
		if err := db.Model(&generationmodel.Task{}).Where("user_id = ? AND idempotency_key = ?", actor.ID, req.IdempotencyKey).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	consumes, broadcasts := 0, 0
	create := func() (*generationsvc.CreateTaskResult, error) {
		return svc.CreateQuotedTask(ctx, actor, cloneCreateTaskRequest(req), price, func(tx *gorm.DB) error {
			if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
				return errors.New("授权回调没有事务")
			}
			consumes++
			return nil
		}, func() {
			broadcasts++
			if count() != 1 {
				t.Error("通知时任务尚不可见")
			}
		})
	}
	if _, err = create(); !errors.Is(err, fault) {
		t.Fatalf("未命中故障点: %v", err)
	}
	if count() != 0 || broadcasts != 0 || submits != 0 || consumes != 1 {
		t.Fatalf("回滚后任务=%d 广播=%d 提交=%d 回调=%d", count(), broadcasts, submits, consumes)
	}
	inject = false
	first, err := create()
	if err != nil {
		t.Fatal(err)
	}
	replay, err := create()
	if err != nil {
		t.Fatal(err)
	}
	if first.Task.ID == "" || first.Task.ID != replay.Task.ID || count() != 1 || broadcasts != 1 || submits != 1 || consumes != 2 {
		t.Fatalf("提交和重放后任务=%d 广播=%d 提交=%d 回调=%d", count(), broadcasts, submits, consumes)
	}
}
