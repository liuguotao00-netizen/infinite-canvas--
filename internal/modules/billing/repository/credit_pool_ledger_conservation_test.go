package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

// assertPoolLedgerConservation 校验指定账户全部账本流水按池严格满足数学守恒：
// 每条流水 prevAvail + availableDelta == availableAfter、prevResv + reservedDelta == reservedAfter，
// 且末条各池快照与 credit_accounts 持久化余额逐位一致。
func assertPoolLedgerConservation(t *testing.T, db *gorm.DB, userID string) []billingmodel.CreditLedgerEntry {
	t.Helper()
	var rows []billingmodel.CreditLedgerEntry
	if err := db.Where("user_id = ?", userID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("query ledger rows: %v", err)
	}
	avail := map[billingdto.CreditPool]int64{
		billingdto.CreditPoolGeneral: 0,
		billingdto.CreditPoolImage:   0,
		billingdto.CreditPoolVideo:   0,
	}
	resv := map[billingdto.CreditPool]int64{
		billingdto.CreditPoolGeneral: 0,
		billingdto.CreditPoolImage:   0,
		billingdto.CreditPoolVideo:   0,
	}
	for idx, row := range rows {
		pool := billingdto.CreditPool(row.Pool)
		if pool != billingdto.CreditPoolGeneral && pool != billingdto.CreditPoolImage && pool != billingdto.CreditPoolVideo {
			t.Fatalf("ledger[%d] id=%s has invalid pool %q", idx, row.ID, row.Pool)
		}
		wantAvail := avail[pool] + row.AvailableDeltaMicrocredits
		wantResv := resv[pool] + row.ReservedDeltaMicrocredits
		if row.AvailableAfterMicrocredits != wantAvail {
			t.Fatalf("ledger[%d] id=%s type=%s pool=%s avail conservation broken: prev(%d) + delta(%d) = %d != after(%d)",
				idx, row.ID, row.Type, pool, avail[pool], row.AvailableDeltaMicrocredits, wantAvail, row.AvailableAfterMicrocredits)
		}
		if row.ReservedAfterMicrocredits != wantResv {
			t.Fatalf("ledger[%d] id=%s type=%s pool=%s reserved conservation broken: prev(%d) + delta(%d) = %d != after(%d)",
				idx, row.ID, row.Type, pool, resv[pool], row.ReservedDeltaMicrocredits, wantResv, row.ReservedAfterMicrocredits)
		}
		switch row.Type {
		case billingdto.CreditLedgerReserve:
			if row.AmountMicrocredits != row.AvailableDeltaMicrocredits || row.AvailableDeltaMicrocredits != -row.ReservedDeltaMicrocredits {
				t.Fatalf("ledger[%d] id=%s reserve delta mismatch: amount=%d availDelta=%d resvDelta=%d",
					idx, row.ID, row.AmountMicrocredits, row.AvailableDeltaMicrocredits, row.ReservedDeltaMicrocredits)
			}
		case billingdto.CreditLedgerRefund:
			if row.AmountMicrocredits != row.AvailableDeltaMicrocredits || row.AvailableDeltaMicrocredits != -row.ReservedDeltaMicrocredits {
				t.Fatalf("ledger[%d] id=%s refund delta mismatch: amount=%d availDelta=%d resvDelta=%d",
					idx, row.ID, row.AmountMicrocredits, row.AvailableDeltaMicrocredits, row.ReservedDeltaMicrocredits)
			}
		case billingdto.CreditLedgerConsume:
			if row.AmountMicrocredits != row.AvailableDeltaMicrocredits+row.ReservedDeltaMicrocredits {
				t.Fatalf("ledger[%d] id=%s consume amount mismatch: amount=%d availDelta=%d resvDelta=%d",
					idx, row.ID, row.AmountMicrocredits, row.AvailableDeltaMicrocredits, row.ReservedDeltaMicrocredits)
			}
		}
		avail[pool] = row.AvailableAfterMicrocredits
		resv[pool] = row.ReservedAfterMicrocredits
	}
	account, err := NewStore(db).GetOrCreateCreditAccount(userID)
	if err != nil {
		t.Fatalf("load credit account: %v", err)
	}
	if account.AvailableMicrocredits != avail[billingdto.CreditPoolGeneral] || account.ReservedMicrocredits != resv[billingdto.CreditPoolGeneral] {
		t.Fatalf("general pool final mismatch: account=(%d,%d) ledger=(%d,%d)",
			account.AvailableMicrocredits, account.ReservedMicrocredits, avail[billingdto.CreditPoolGeneral], resv[billingdto.CreditPoolGeneral])
	}
	if account.ImageAvailableMicrocredits != avail[billingdto.CreditPoolImage] || account.ImageReservedMicrocredits != resv[billingdto.CreditPoolImage] {
		t.Fatalf("image pool final mismatch: account=(%d,%d) ledger=(%d,%d)",
			account.ImageAvailableMicrocredits, account.ImageReservedMicrocredits, avail[billingdto.CreditPoolImage], resv[billingdto.CreditPoolImage])
	}
	if account.VideoAvailableMicrocredits != avail[billingdto.CreditPoolVideo] || account.VideoReservedMicrocredits != resv[billingdto.CreditPoolVideo] {
		t.Fatalf("video pool final mismatch: account=(%d,%d) ledger=(%d,%d)",
			account.VideoAvailableMicrocredits, account.VideoReservedMicrocredits, avail[billingdto.CreditPoolVideo], resv[billingdto.CreditPoolVideo])
	}
	return rows
}

func TestMixedPoolLedgerBalanceConservation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	userID := "u-mixed-conservation"

	// 1. 初始三池入账：通用 1000、图片 300、视频 200。
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolGeneral, 1000, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerAdminGrant, Note: "seed general",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolImage, 300, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerAdminGrant, Note: "seed image",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolVideo, 200, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerAdminGrant, Note: "seed video",
	}); err != nil {
		t.Fatal(err)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 2. 混合池预占（图片 500 = 图片池 300 + 通用池 200）→ 切线增差补冻 → 切线减差释放 → 同池结算+退差。
	order1, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "mix-order-1", RequestHash: "h1",
		ModelKey: "img-a", Pool: string(billingdto.CreditPoolImage), Capability: "image",
		ReservedAmountMicrocredits: 500, AmountMicrocredits: 500,
	})
	if err != nil {
		t.Fatalf("reserve order1: %v", err)
	}
	if order1.FromPreferredMicro != 300 || order1.FromGeneralMicro != 200 {
		t.Fatalf("order1 split = (%d, %d)", order1.FromPreferredMicro, order1.FromGeneralMicro)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 图片池补充 50，为切线混合池增差做准备。
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolImage, 50, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerAdminGrant, Note: "topup image",
	}); err != nil {
		t.Fatal(err)
	}

	// 切线增差 500 → 620（+120 = 图片 50 + 通用 70）。
	if err := db.Transaction(func(tx *gorm.DB) error {
		adj, txErr := AdjustBillingOrderReserveInTx(tx, order1, 620, "ch-b", "img-b", "切线涨价补冻")
		if txErr != nil {
			return txErr
		}
		order1.ReservedAmountMicrocredits = adj.ReservedAmountMicrocredits
		order1.FromPreferredMicro = adj.FromPreferredMicro
		order1.FromGeneralMicro = adj.FromGeneralMicro
		return TransitionBillingOrderTx(tx, order1.ID, order1.Status, order1.Status, map[string]any{
			"reserved_amount_microcredits": adj.ReservedAmountMicrocredits,
			"from_preferred_micro":         adj.FromPreferredMicro,
			"from_general_micro":           adj.FromGeneralMicro,
		})
	}); err != nil {
		t.Fatalf("adjust reserve up: %v", err)
	}
	if order1.FromPreferredMicro != 350 || order1.FromGeneralMicro != 270 {
		t.Fatalf("order1 after up split = (%d, %d)", order1.FromPreferredMicro, order1.FromGeneralMicro)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 切线减差 620 → 300（释放 320 = 先通用 270 + 再图片 50）。
	if err := db.Transaction(func(tx *gorm.DB) error {
		adj, txErr := AdjustBillingOrderReserveInTx(tx, order1, 300, "ch-c", "img-c", "切线降价释放")
		if txErr != nil {
			return txErr
		}
		order1.ReservedAmountMicrocredits = adj.ReservedAmountMicrocredits
		order1.FromPreferredMicro = adj.FromPreferredMicro
		order1.FromGeneralMicro = adj.FromGeneralMicro
		return TransitionBillingOrderTx(tx, order1.ID, order1.Status, order1.Status, map[string]any{
			"reserved_amount_microcredits": adj.ReservedAmountMicrocredits,
			"from_preferred_micro":         adj.FromPreferredMicro,
			"from_general_micro":           adj.FromGeneralMicro,
		})
	}); err != nil {
		t.Fatalf("adjust reserve down: %v", err)
	}
	if order1.FromPreferredMicro != 300 || order1.FromGeneralMicro != 0 {
		t.Fatalf("order1 after down split = (%d, %d)", order1.FromPreferredMicro, order1.FromGeneralMicro)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 结算 order1：实收 220（同池图片先 consume 220，再 refund 80；两条流水必须逐步守恒，不得共用最终余额）。
	if _, err := store.SettleBillingAtomic(order1.ID, func(_ *gorm.DB, o *billingdto.BillingOrder) (BillingSettlePatch, error) {
		return BillingSettlePatch{
			ActualMicro: 220,
			Consume:     billingdto.CreditLedgerEntry{UserID: o.UserID, Type: billingdto.CreditLedgerConsume, Pool: o.Pool, Note: "结算实收 220"},
		}, nil
	}); err != nil {
		t.Fatalf("settle order1: %v", err)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 3. 混合池预占（视频 450 = 视频 200 + 通用 250）→ 结算实收 300（视频 consume 200；通用先 consume 100 再 refund 150）。
	order2, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "mix-order-2", RequestHash: "h2",
		ModelKey: "vid-a", Pool: string(billingdto.CreditPoolVideo), Capability: "video",
		ReservedAmountMicrocredits: 450, AmountMicrocredits: 450,
	})
	if err != nil {
		t.Fatalf("reserve order2: %v", err)
	}
	if _, err := store.SettleBillingAtomic(order2.ID, func(_ *gorm.DB, o *billingdto.BillingOrder) (BillingSettlePatch, error) {
		return BillingSettlePatch{
			ActualMicro: 300,
			Consume:     billingdto.CreditLedgerEntry{UserID: o.UserID, Type: billingdto.CreditLedgerConsume, Pool: o.Pool, Note: "混合池结算 300"},
		}, nil
	}); err != nil {
		t.Fatalf("settle order2: %v", err)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 4. 混合池预占（图片 200 = 图片 130 + 通用 70）→ 超预占补扣结算 260（图片 consume 130 + 通用 consume 预占 70 补扣可用 60）。
	order3, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "mix-order-3", RequestHash: "h3",
		ModelKey: "img-tok", Pool: string(billingdto.CreditPoolImage), Capability: "image",
		ReservedAmountMicrocredits: 200, AmountMicrocredits: 200,
	})
	if err != nil {
		t.Fatalf("reserve order3: %v", err)
	}
	if _, err := store.SettleBillingAtomic(order3.ID, func(_ *gorm.DB, o *billingdto.BillingOrder) (BillingSettlePatch, error) {
		return BillingSettlePatch{
			ActualMicro: 260,
			Consume:     billingdto.CreditLedgerEntry{UserID: o.UserID, Type: billingdto.CreditLedgerConsume, Pool: o.Pool, Note: "超预占补扣结算 260"},
		}, nil
	}); err != nil {
		t.Fatalf("settle order3: %v", err)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 5. 混合池全额退款 → 混合池恢复补扣（视频充 100，预占 250 = 视频 100 + 通用 150 → 全退 → 恢复补扣 180 = 视频 100 + 通用 80）。
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolVideo, 100, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerAdminGrant, Note: "topup video",
	}); err != nil {
		t.Fatal(err)
	}
	order4, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "mix-order-4", RequestHash: "h4",
		ModelKey: "vid-ref", Pool: string(billingdto.CreditPoolVideo), Capability: "video",
		ReservedAmountMicrocredits: 250, AmountMicrocredits: 250,
	})
	if err != nil {
		t.Fatalf("reserve order4: %v", err)
	}
	if err := store.RefundBillingOrder(order4.ID, "任务失败混合池全额退款"); err != nil {
		t.Fatalf("refund order4: %v", err)
	}
	assertPoolLedgerConservation(t, db, userID)

	if err := db.Transaction(func(tx *gorm.DB) error {
		locked, txErr := LockBillingOrder(tx, order4.ID)
		if txErr != nil {
			return txErr
		}
		return NewStore(tx).RestoreRefundedOrderWithAmountInTx(tx, locked, 180, "管理员恢复补扣混合池", "req-restore")
	}); err != nil {
		t.Fatalf("restore order4: %v", err)
	}
	assertPoolLedgerConservation(t, db, userID)

	// 6. 混合池直接消费 ConsumePoolCreditsWithLedger（图片充 60，直接消费 140 = 图片 60 + 通用 80）。
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolImage, 60, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerAdminGrant, Note: "topup image direct",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConsumePoolCreditsWithLedger(userID, billingdto.CreditPoolImage, 140, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerConsume, Note: "混合池直接消费 140",
	}); err != nil {
		t.Fatalf("direct consume: %v", err)
	}
	rows := assertPoolLedgerConservation(t, db, userID)

	// 验证每笔混合池操作确实拆分写入了对应双池流水。
	var order2ConsumePools []string
	var order2RefundPools []string
	for _, row := range rows {
		if row.BillingOrderID != order2.ID {
			continue
		}
		if row.Type == billingdto.CreditLedgerConsume {
			order2ConsumePools = append(order2ConsumePools, row.Pool)
		}
		if row.Type == billingdto.CreditLedgerRefund {
			order2RefundPools = append(order2RefundPools, row.Pool)
		}
	}
	if len(order2ConsumePools) != 2 || len(order2RefundPools) != 1 || order2RefundPools[0] != string(billingdto.CreditPoolGeneral) {
		t.Fatalf("order2 mixed pool split unexpected: consume=%v refund=%v", order2ConsumePools, order2RefundPools)
	}
}
