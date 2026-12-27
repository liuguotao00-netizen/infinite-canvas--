package bootstrap

import (
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// TestSyncRouteSwitchNoPoolDeadlock 在真实 PostgreSQL 单连接池（MaxOpenConns=1）下验证：
// 建单、同步自动切线与终态结算事务全程复用传入 tx，绝不向连接池二次借连接触发自死锁。
func TestSyncRouteSwitchNoPoolDeadlock(t *testing.T) {
	store := openTestStore(t)
	f := newLogicalPricingFixtureOnStore(t, store)
	// channelB(12) 优先、channelA(8) 备用：停用 B 触发同步降价自动切线与预占释放。
	reverse := f.createLogicalModel(t, "lp-pool-single-conn", "channel", 0, 50, 100)
	created := f.createTask(t, reverse.ID, "lp-pool-single-conn-task")
	if err := f.env.store.Model(&channelsmodel.ChannelModel{}).
		Where("channel_id = ? AND model_key = ?", f.channelB, f.modelKeyB).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	f.env.channels.InvalidateCatalog()

	// 将底层连接池压至 1 个连接：若同步切线事务内任意一层丢弃 tx 绕回外层连接池，立即死锁超时。
	sqlDB, err := store.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	t.Cleanup(func() {
		sqlDB.SetMaxOpenConns(10)
	})

	f.runWorkerUntil(t, 10*time.Second, func() bool {
		latest, _ := f.orderForTask(t, created.Task.ID)
		return latest.Status == taskstate.TaskStatusSucceeded
	})

	sqlDB.SetMaxOpenConns(10)
	updated, order := f.orderForTask(t, created.Task.ID)
	if updated.RouteID != reverse.Routes[1].ID || updated.Status != taskstate.TaskStatusSucceeded {
		t.Fatalf("task not switched cleanly: route=%s status=%s", updated.RouteID, updated.Status)
	}
	if order.ChannelID != f.channelA || order.Status != billingdto.BillingStatusSettled || order.ActualAmountMicrocredits != 8_000_000 {
		t.Fatalf("order not settled cleanly: %#v", order)
	}
}
