package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/pluginruntime"
)

func seedCreditedOrders(t *testing.T, count int, providerID, creditedAt string) (*gorm.DB, []paymentmodel.PaymentOrder) {
	t.Helper()
	store := openPaymentTestStore(t)
	orders := make([]paymentmodel.PaymentOrder, 0, count)
	for i := 0; i < count; i++ {
		orders = append(orders, paymentmodel.PaymentOrder{
			ID: fmt.Sprintf("ord-%05d", i), UserID: "reconcile-user", MerchantOrderNo: fmt.Sprintf("mch-%05d", i),
			IdempotencyKey: fmt.Sprintf("idem-%05d", i), ProviderID: providerID, ProviderTradeNo: fmt.Sprintf("trade-%05d", i),
			Status: paymentdto.PaymentOrderStatusCredited, ProductKind: paymentdto.ProductKindCredits,
			AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
			CreditedAt: creditedAt, CreatedAt: creditedAt, UpdatedAt: creditedAt,
		})
	}
	for start := 0; start < len(orders); start += 200 {
		end := min(start+200, len(orders))
		chunk := orders[start:end]
		if err := store.CreateInBatches(&chunk, 200).Error; err != nil {
			t.Fatal(err)
		}
	}
	return store, orders
}

func TestListCreditedPaymentOrdersBetweenCoversMoreThanLegacyLimit(t *testing.T) {
	providerID := "alipay-page-pay"
	start, end := "2026-12-18T16:00:00Z", "2026-12-19T16:00:00Z"
	for _, count := range []int{0, 200, 201, 1000} {
		t.Run(fmt.Sprintf("orders-%d", count), func(t *testing.T) {
			store, _ := seedCreditedOrders(t, count, providerID, "2026-12-19T02:00:00Z")
			got, err := paymentrepository.NewStore(store).ListCreditedPaymentOrdersBetween(providerID, start, end)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != count {
				t.Fatalf("credited orders = %d, want %d", len(got), count)
			}
			seen := map[string]bool{}
			for _, order := range got {
				if seen[order.ID] {
					t.Fatalf("duplicate order %s in keyset pagination", order.ID)
				}
				seen[order.ID] = true
			}
		})
	}
}

func TestComparePaymentTradeBillDetectsBothDirectionsAt1000Orders(t *testing.T) {
	providerID := "alipay-page-pay"
	creditedAt := "2026-12-19T02:00:00Z"
	store, _ := seedCreditedOrders(t, 1000, providerID, creditedAt)
	local, err := paymentrepository.NewStore(store).ListCreditedPaymentOrdersBetween(providerID, "2026-12-18T16:00:00Z", "2026-12-19T16:00:00Z")
	if err != nil || len(local) != 1000 {
		t.Fatalf("local credited = %d err=%v", len(local), err)
	}
	svc := New(store, nil)
	run := &paymentdto.PaymentReconciliationRun{ID: "run-1000", ProviderID: providerID, BillDate: "2026-12-19", Kind: "trade_bill"}
	records := make([]payment.BillRecord, 0, len(local)+1)
	for _, order := range local {
		records = append(records, payment.BillRecord{
			MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: order.ProviderTradeNo,
			AmountFen: order.ChargeAmountFen, Currency: order.ChargeCurrency, ProviderStatus: "SUCCESS",
		})
	}
	records = append(records, payment.BillRecord{MerchantOrderNo: "mch-extra", ProviderTradeNo: "trade-extra", AmountFen: 100, Currency: "CNY"})

	items, matched, recovered, failed, err := svc.comparePaymentTradeBill(store, context.Background(), run, time.Now(), records, local)
	if err != nil {
		t.Fatal(err)
	}
	if matched != 1000 || recovered != 0 || failed != 1 || len(items) != 1001 {
		t.Fatalf("extra direction: matched=%d recovered=%d failed=%d items=%d", matched, recovered, failed, len(items))
	}
	if items[0].ProviderTradeNo != "trade-00000" || items[0].AmountFen != 100 || items[0].Currency != "CNY" {
		t.Fatalf("matched item missing trade/amount/currency = %#v", items[0])
	}
	extra := items[len(items)-1]
	if extra.Result != "local_order_not_found" || extra.MerchantOrderNo != "mch-extra" ||
		extra.ProviderTradeNo != "trade-extra" || extra.AmountFen != 100 || extra.Currency != "CNY" {
		t.Fatalf("extra item = %#v", extra)
	}

	// 反向：本地已入账但渠道账单缺失，全部 1000 条都必须检出，并保留真实交易号、金额与币种。
	items, matched, recovered, failed, err = svc.comparePaymentTradeBill(store, context.Background(), run, time.Now(), nil, local)
	if err != nil {
		t.Fatal(err)
	}
	missing := 0
	for _, item := range items {
		if item.Result == "provider_record_missing" {
			missing++
			if item.ProviderTradeNo == "" || item.AmountFen != 100 || item.Currency != "CNY" {
				t.Fatalf("missing item lacks trade/amount/currency: %#v", item)
			}
		}
	}
	if matched != 0 || recovered != 0 || failed != 1000 || missing != 1000 {
		t.Fatalf("missing direction: matched=%d recovered=%d failed=%d missing=%d", matched, recovered, failed, missing)
	}
}

func TestReconciliationDetailPaginationReturnsRealTotal(t *testing.T) {
	store := openPaymentTestStore(t)
	svc := New(store, nil)
	now := time.Now().UTC().Format(time.RFC3339)
	run := paymentdto.PaymentReconciliationRun{ID: "run-page", ProviderID: "alipay-page-pay", BillDate: "2026-12-19", Kind: "trade_bill", Status: "running", StartedAt: now, CreatedAt: now}
	if err := paymentrepository.NewStore(store).CreatePaymentReconciliationRun(&run, nil); err != nil {
		t.Fatal(err)
	}
	items := make([]paymentdto.PaymentReconciliationItem, 0, 620)
	for i := 0; i < 620; i++ {
		items = append(items, paymentdto.PaymentReconciliationItem{
			ID: fmt.Sprintf("item-%04d", i), RunID: run.ID, MerchantOrderNo: fmt.Sprintf("mch-%04d", i),
			ProviderID: run.ProviderID, ProviderTradeNo: fmt.Sprintf("trade-%04d", i),
			AmountFen: int64(100 + i), Currency: "CNY",
			Result: "provider_record_missing", CreatedAt: now,
		})
	}
	run.Status = "completed"
	if err := paymentrepository.NewStore(store).CompletePaymentReconciliationRun(&run, items); err != nil {
		t.Fatal(err)
	}
	_, pageItems, total, page, pageSize, err := svc.AdminPaymentReconciliationDetail(run.ID, "", 2, 100)
	if err != nil {
		t.Fatal(err)
	}
	if total != 620 || len(pageItems) != 100 || page != 2 || pageSize != 100 {
		t.Fatalf("detail total=%d len=%d page=%d pageSize=%d", total, len(pageItems), page, pageSize)
	}
	if pageItems[0].ProviderTradeNo != "trade-0100" || pageItems[0].AmountFen != 200 || pageItems[0].Currency != "CNY" {
		t.Fatalf("persisted reconciliation item fields drifted: %#v", pageItems[0])
	}
	_, lastItems, _, _, _, err := svc.AdminPaymentReconciliationDetail(run.ID, "", 7, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(lastItems) != 20 {
		t.Fatalf("last page len = %d, want 20", len(lastItems))
	}
}

// HIGH-31：超过 5,957 笔对账明细（6200 * 11 列 = 68,200 > PG 65535 参数上限）通过 CreateInBatches 分批安全落库。
func TestCompletePaymentReconciliationRunBatchesOverPGParamLimit(t *testing.T) {
	store := openPaymentTestStore(t)
	svc := New(store, nil)
	now := time.Now().UTC().Format(time.RFC3339)
	run := paymentdto.PaymentReconciliationRun{
		ID: "run-6200", ProviderID: "alipay-page-pay", BillDate: "2026-12-20",
		Kind: "trade_bill", Status: "running", StartedAt: now, CreatedAt: now,
	}
	repo := paymentrepository.NewStore(store)
	if err := repo.CreatePaymentReconciliationRun(&run, nil); err != nil {
		t.Fatal(err)
	}
	const itemCount = 6200
	items := make([]paymentdto.PaymentReconciliationItem, 0, itemCount)
	for i := 0; i < itemCount; i++ {
		items = append(items, paymentdto.PaymentReconciliationItem{
			ID: fmt.Sprintf("pri-batch-%05d", i), RunID: run.ID, ProviderID: run.ProviderID,
			MerchantOrderNo: fmt.Sprintf("mch-batch-%05d", i), ProviderTradeNo: fmt.Sprintf("trade-batch-%05d", i),
			AmountFen: 100, Currency: "CNY", Result: "matched", CreatedAt: now,
		})
	}
	run.Status = "completed"
	run.Scanned = itemCount
	run.MatchItems = itemCount
	run.CompletedAt = now
	if err := repo.CompletePaymentReconciliationRun(&run, items); err != nil {
		t.Fatalf("CompletePaymentReconciliationRun(6200 items) failed: %v", err)
	}
	_, pageItems, total, _, _, err := svc.AdminPaymentReconciliationDetail(run.ID, "", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if total != itemCount || len(pageItems) != 50 {
		t.Fatalf("total=%d pageItems=%d, want %d/50", total, len(pageItems), itemCount)
	}
}

// REG-H-03：已付会员订单目标用户组被删时，日对账绝不谎报 recovered，
// 必须将明细标记为 membership_group_missing 且计入 failed，同时保留 anomaly 审计记录。
func TestComparePaymentTradeBillMembershipGroupMissingNotReportedAsRecovered(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{
		ID: "u-reconcile-mem-missing", Username: "reconcile-mem-missing",
		Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now,
	}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchantOrderNo := "mch-reconcile-mem-missing"
	tradeNo := "trade-reconcile-mem-missing"
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0",
			Name: "支付宝", CheckoutMode: "redirect",
		},
		queryFn: func(payment.QueryRequest) (payment.Result, error) {
			return payment.Result{
				MerchantOrderNo: merchantOrderNo,
				ProviderTradeNo: tradeNo,
				ProviderStatus:  "TRADE_SUCCESS",
				AmountFen:       1990,
				Currency:        "CNY",
				Paid:            true,
				PaidAt:          time.Now().UTC(),
			}, nil
		},
	}
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(func(string, []pluginruntime.PaymentPluginSpec) (pluginruntime.PaymentBuildResult, error) {
		return pluginruntime.PaymentBuildResult{Registry: registry, Invalid: map[string]string{}, Digests: map[string]string{}}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	cfgValues := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller"}
	cipher, err := payment.ConfigCipher(cfgValues)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(cfgValues)
	digest := sha256.Sum256(plain)
	cfgRow := &paymentmodel.PaymentProviderConfig{
		ID: "ppc-reconcile-mem", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, Enabled: true, CloseAfterMinutes: 30,
		ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	order := paymentmodel.PaymentOrder{
		ID: "ord-reconcile-mem-missing", UserID: user.ID, IdempotencyKey: "idem-reconcile-mem-missing",
		MerchantOrderNo: merchantOrderNo, ProductID: "prod-vip-deleted", ProductName: "已删用户组月卡",
		ProductKind: paymentdto.ProductKindMembership, ProductSnapshotAt: now,
		MembershipDays: 30, MembershipGroup: "deleted-vip-group", CreditsMicrocredits: 1_000_000,
		AmountFen: 1990, Currency: "CNY", ChargeAmountFen: 1990, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusPending, ProviderID: provider.descriptor.ID,
		PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		ConfigVersion: cfgRow.ConfigDigest, ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	svc := New(store, center)
	run := &paymentdto.PaymentReconciliationRun{
		ID: "run-mem-missing", ProviderID: provider.descriptor.ID, BillDate: "2026-12-25", Kind: "trade_bill",
	}
	records := []payment.BillRecord{{
		MerchantOrderNo: merchantOrderNo, ProviderTradeNo: tradeNo,
		ProviderStatus: "SUCCESS", AmountFen: 1990, Currency: "CNY", PaidAt: time.Now().UTC(),
	}}
	items, matched, recovered, failed, err := svc.comparePaymentTradeBill(store, context.Background(), run, time.Now(), records, nil)
	if err != nil {
		t.Fatalf("comparePaymentTradeBill: %v", err)
	}
	if matched != 0 || recovered != 0 || failed != 1 || len(items) != 1 {
		t.Fatalf("counts = (matched=%d, recovered=%d, failed=%d, items=%d), want (0, 0, 1, 1)", matched, recovered, failed, len(items))
	}
	if items[0].Result != paymentdto.PaymentAnomalyKindMembershipGroupMissing {
		t.Fatalf("item.Result = %q, want %q (must never report recovered)", items[0].Result, paymentdto.PaymentAnomalyKindMembershipGroupMissing)
	}
	var reloaded paymentmodel.PaymentOrder
	if err := store.Where("id = ?", order.ID).First(&reloaded).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != paymentdto.PaymentOrderStatusPaidAnomaly {
		t.Fatalf("order status = %s, want paid_anomaly (not credited)", reloaded.Status)
	}
	var anomalyCount int64
	if err := store.Model(&paymentmodel.PaymentAnomaly{}).
		Where("order_id = ? AND kind = ?", merchantOrderNo, paymentdto.PaymentAnomalyKindMembershipGroupMissing).
		Count(&anomalyCount).Error; err != nil || anomalyCount != 1 {
		t.Fatalf("anomalyCount = %d err=%v, want 1", anomalyCount, err)
	}
}

// REG-H-07：验证批量查单 MapPaymentOrdersByProviderMerchants 超过 500 条分批加载与渠道隔离。
func TestMapPaymentOrdersByProviderMerchantsBatchesOver500(t *testing.T) {
	providerID := "alipay-page-pay"
	store, orders := seedCreditedOrders(t, 1200, providerID, "2026-12-25T02:00:00Z")
	keys := make([]string, 0, len(orders)+2)
	for _, o := range orders {
		keys = append(keys, o.MerchantOrderNo)
	}
	keys = append(keys, "mch-not-exist", orders[0].MerchantOrderNo) // 含不存在单号与重复项

	got, err := paymentrepository.NewStore(store).MapPaymentOrdersByProviderMerchants(providerID, keys)
	if err != nil {
		t.Fatalf("MapPaymentOrdersByProviderMerchants: %v", err)
	}
	if len(got) != 1200 {
		t.Fatalf("len(got) = %d, want 1200", len(got))
	}
	if _, ok := got["mch-not-exist"]; ok {
		t.Fatal("non-existent order should not be present")
	}
	// 其他渠道隔离：相同单号换 providerID 不得命中。
	other, err := paymentrepository.NewStore(store).MapPaymentOrdersByProviderMerchants("wechat-native", keys[:10])
	if err != nil || len(other) != 0 {
		t.Fatalf("other provider hit = %d err=%v, want 0", len(other), err)
	}
}
