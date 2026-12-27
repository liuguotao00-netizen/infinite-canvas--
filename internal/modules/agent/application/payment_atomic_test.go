package application

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/service"
)

func TestPaymentConsumptionRollsBackAndOnlyOneWins(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	db, s := newTestService(t, ports)
	ctx := t.Context()
	now := time.Now().UTC()
	c, e := service.FreezeAction(dto.ActionIntent{UserID: "u", ProjectID: "p", ConversationID: "c", Runtime: "external", RunID: "r", CallID: "call", Tool: "generate_image", Stage: "media", Version: 1, Revision: 1, PolicyRevision: 1, Command: `{"amount":42}`}, now)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.store.StageAction(ctx, &c); e != nil {
		t.Fatal(e)
	}
	d := dto.ActionDecision{ProjectID: "p", ConversationID: "c", ApprovalID: c.Approval.ID, Digest: c.Intent.Digest, Key: "k", Version: 1}
	if e = s.store.DecideAction(ctx, "u", d, "approved", now); e != nil {
		t.Fatal(e)
	}
	fault := errors.New("注入预占和任务落库后故障")
	consume := func(inject bool) error {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := s.store.ConsumePayment(ctx, tx, c); err != nil {
				return err
			}
			id := c.Attempt.ID
			if err := tx.Table("billing_orders").Create(map[string]any{
				"id": id, "user_id": "u", "idempotency_key": id, "request_hash": c.Intent.Digest,
				"status": "reserved", "reserved_amount_microcredits": 42,
			}).Error; err != nil {
				return err
			}
			if err := tx.Table("tasks").Create(map[string]any{
				"id": id, "user_id": "u", "project_id": "p", "idempotency_key": id, "request_hash": c.Intent.Digest,
				"billing_order_id": id, "status": "queued", "type": "canvas_image", "execution_kind": "standard",
			}).Error; err != nil {
				return err
			}
			if inject {
				return fault
			}
			return nil
		})
	}
	check := func(want int64) {
		t.Helper()
		for _, table := range []string{"billing_orders", "tasks"} {
			var count int64
			if err := db.Table(table).Where("user_id=? AND idempotency_key=?", "u", c.Attempt.ID).Count(&count).Error; err != nil || count != want {
				t.Fatalf("%s count=%d want=%d err=%v", table, count, want, err)
			}
		}
	}
	if e := consume(true); !errors.Is(e, fault) {
		t.Fatalf("故障未触发 %v", e)
	}
	check(0)
	var winners atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if consume(false) == nil {
				winners.Add(1)
			}
		}()
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("重复消费 %d", winners.Load())
	}
	check(1)
}
