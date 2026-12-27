package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// 回归验证：
// 1. 上游返回 401/403 明确未受理时，触发分布式线路熔断并在同一次 worker 执行内同步自动切线至备线成功；
// 2. Agent 同步直连文本步在主线失败且备线更贵时绝不暂停，直接失败并全额退款；
// 3. 同步自动切线（12->8）事务内严格先锁 users 行再锁 credit_accounts -> tasks -> billing_orders。
func TestSyncAutoRouteSwitchAndCircuitBreaker(t *testing.T) {
	t.Run("upstream-401-breaks-circuit-and-sync-switches-to-backup", func(t *testing.T) {
		f := newLogicalPricingFixture(t)
		var authFailHits atomic.Int32
		authFailServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authFailHits.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
		}))
		t.Cleanup(authFailServer.Close)
		if err := f.env.store.Model(&channelsmodel.ModelChannel{}).
			Where("id = ?", f.channelA).Update("base_url", authFailServer.URL).Error; err != nil {
			t.Fatal(err)
		}
		// unified 模式下 A(priority=100) 返回 401 → 触发 channel:A 10m 熔断 → 同步切到 B(priority=50) 成功。
		unified := f.createLogicalModel(t, "lm-cb-401-sync", "unified", 10_000_000, 100, 50)
		created := f.createTask(t, unified.ID, "cb-401-sync-task")
		f.runWorkerUntil(t, 10*time.Second, func() bool {
			task, _ := f.orderForTask(t, created.Task.ID)
			return task.Status == taskstate.TaskStatusSucceeded
		})
		afterTask, afterOrder := f.orderForTask(t, created.Task.ID)
		if afterTask.RouteID != unified.Routes[1].ID || afterOrder.ChannelID != f.channelB ||
			afterOrder.Status != billingdto.BillingStatusSettled || afterOrder.ActualAmountMicrocredits != 10_000_000 ||
			afterOrder.CostPricing.UnitPriceMicrocredits != 7_000_000 {
			t.Fatalf("expected sync switch to channelB with locked price 10M & cost 7M, got task=%+v order=%+v", afterTask, afterOrder)
		}
		if authFailHits.Load() != 1 {
			t.Fatalf("expected channelA hit once before circuit break, got %d", authFailHits.Load())
		}
		// 路由模拟必须立刻反映 channelA 已被熔断（Blocked=true, InPool=false），channelB 进入候选池。
		sim, err := f.env.channels.SimulateLogicalModelRoute(f.admin, unified.ID, channelssvc.ModelRequestIntent{Capability: "text"})
		if err != nil {
			t.Fatalf("simulate route: %v", err)
		}
		if len(sim.Candidates) != 2 || !sim.Candidates[0].Blocked || sim.Candidates[0].InPool || sim.Candidates[1].Blocked || !sim.Candidates[1].InPool {
			t.Fatalf("expected channelA blocked and channelB in pool, got %+v", sim.Candidates)
		}
	})

	t.Run("direct-agent-text-step-fails-fast-when-backup-exceeds-charge-limit", func(t *testing.T) {
		f := newLogicalPricingFixture(t)
		rejectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"channelA rejected before execution"}}`))
		}))
		t.Cleanup(rejectServer.Close)
		if err := f.env.store.Model(&channelsmodel.ModelChannel{}).
			Where("id = ?", f.channelA).Update("base_url", rejectServer.URL).Error; err != nil {
			t.Fatal(err)
		}
		lm := f.createLogicalModel(t, "lm-direct-agent-rsw", "channel", 0, 100, 50)
		res, err := f.env.generation.ExecuteDirectTextStep(context.Background(), f.user, generationdto.DirectTextStepRequest{
			LogicalModelID:         lm.ID,
			Operation:              "agent_text",
			ProjectID:              "proj-1",
			ClientTaskID:           "client-direct-agent-1",
			IdempotencyKey:         "direct-agent-rsw-1",
			AgentTurnID:            "turn-rsw-1",
			MaxCreditsMicrocredits: 20_000_000,
			Input: map[string]any{
				"mode": "text", "operation": "agent_text", "prompt": "plan", "config": map[string]any{},
				"messages": []any{map[string]any{"role": "user", "content": "plan"}},
			},
		}, nil)
		if err != nil {
			t.Fatalf("ExecuteDirectTextStep returned unexpected infra error: %v", err)
		}
		if res == nil || res.ErrorCode == "" || res.BillingOrderID == "" {
			t.Fatalf("expected direct step failure with refunded order, got %+v", res)
		}
		var order billingmodel.BillingOrder
		if err := f.env.store.Where("id = ?", res.BillingOrderID).First(&order).Error; err != nil {
			t.Fatal(err)
		}
		if order.Status != billingdto.BillingStatusRefunded || order.ChannelID != f.channelA {
			t.Fatalf("direct agent step failed order status=%q channel=%q, want refunded on %s", order.Status, order.ChannelID, f.channelA)
		}
		var taskCount int64
		_ = f.env.store.Model(&generationmodel.Task{}).Where("user_id = ?", f.userID).Count(&taskCount).Error
		if taskCount != 0 {
			t.Fatalf("direct agent text step must not create tasks rows, got %d", taskCount)
		}
	})

	t.Run("auto-route-switch-locks-user-before-credit-account", func(t *testing.T) {
		f := newLogicalPricingFixture(t)
		lm := f.createLogicalModel(t, "lm-auto-rsw-order", "channel", 0, 50, 100)
		created := f.createTask(t, lm.ID, "auto-rsw-lock-order")
		origTask, origOrder := f.orderForTask(t, created.Task.ID)
		if origOrder.ChannelID != f.channelB {
			t.Fatalf("expected initial route on channelB, got %s", origOrder.ChannelID)
		}
		if err := f.env.store.Model(&channelsmodel.ChannelModel{}).
			Where("channel_id = ? AND model_key = ?", f.channelB, f.modelKeyB).Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
		f.env.channels.InvalidateCatalog()

		var lockSeq []string
		cbName := "test:auto_rsw_lock_order"
		_ = f.env.store.Callback().Query().Before("gorm:query").Register(cbName, func(db *gorm.DB) {
			if db.Statement == nil {
				return
			}
			if _, ok := db.Statement.ConnPool.(gorm.TxCommitter); !ok {
				return
			}
			tbl := db.Statement.Table
			if tbl == "users" || tbl == "credit_accounts" || tbl == "tasks" {
				lockSeq = append(lockSeq, tbl)
			}
		})
		defer func() { _ = f.env.store.Callback().Query().Remove(cbName) }()

		f.runWorkerUntil(t, 10*time.Second, func() bool {
			task, _ := f.orderForTask(t, created.Task.ID)
			return task.Status == taskstate.TaskStatusSucceeded
		})
		afterTask, afterOrder := f.orderForTask(t, created.Task.ID)
		if afterTask.Status != taskstate.TaskStatusSucceeded || afterOrder.Status != billingdto.BillingStatusSettled {
			t.Fatalf("task=%s order=%s, want succeeded+settled", afterTask.Status, afterOrder.Status)
		}
		if afterTask.RouteID == origTask.RouteID || afterOrder.ChannelID != f.channelA {
			t.Fatalf("expected auto route switch from %s(%s) to channelA, got route=%s channel=%s",
				origTask.RouteID, origOrder.ChannelID, afterTask.RouteID, afterOrder.ChannelID)
		}
		if afterOrder.ActualAmountMicrocredits != 8_000_000 {
			t.Fatalf("actual=%d, want 8000000", afterOrder.ActualAmountMicrocredits)
		}
		usersIdx, accountIdx := -1, -1
		for i, tbl := range lockSeq {
			if tbl == "users" && usersIdx < 0 {
				usersIdx = i
			}
			if usersIdx >= 0 && tbl == "credit_accounts" {
				accountIdx = i
				break
			}
		}
		if usersIdx < 0 || accountIdx < 0 || usersIdx > accountIdx {
			raw, _ := json.Marshal(lockSeq)
			t.Fatalf("expected users locked before credit_accounts in auto route switch tx, got sequence %s", string(raw))
		}
	})
}
