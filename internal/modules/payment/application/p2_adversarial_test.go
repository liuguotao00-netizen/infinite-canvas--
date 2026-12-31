package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	billingsvc "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/shared/pluginruntime"
)

type dynamicNotifyProvider struct {
	*raceTestProvider
	verifyFn func(rawBody []byte) (payment.Notification, error)
}

func (p *dynamicNotifyProvider) VerifyNotification(_ context.Context, _ payment.Config, _ http.Header, rawBody []byte) (payment.Notification, error) {
	return p.verifyFn(rawBody)
}

type queryCountProvider struct {
	*raceTestProvider
	queryHits atomic.Int32
	queryRes  payment.Result
	queryErr  error
}

func (p *queryCountProvider) QueryOrder(context.Context, payment.Config, payment.QueryRequest) (payment.Result, error) {
	p.queryHits.Add(1)
	return p.queryRes, p.queryErr
}

// H-A3：缺省 EventID 的非付款通知（WAIT_BUYER_PAY）与后续同交易号的真实付款通知（TRADE_SUCCESS）绝不碰撞丢单。
func TestNonPaidNotificationDoesNotCollideWithSubsequentPaidNotification(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-ha3", Username: "ha3-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchant := "mch-ha3-collide"
	tradeNo := "trade-ha3-same-no"
	provider := &dynamicNotifyProvider{
		raceTestProvider: &raceTestProvider{descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0", Name: "支付宝", CheckoutMode: "redirect",
		}},
		verifyFn: func(rawBody []byte) (payment.Notification, error) {
			if string(rawBody) == "wait" {
				return payment.Notification{
					EventID: "",
					Result: payment.Result{
						MerchantOrderNo: merchant, ProviderTradeNo: tradeNo, ProviderStatus: "WAIT_BUYER_PAY",
						AmountFen: 100, Currency: "CNY", Paid: false,
					},
				}, nil
			}
			return payment.Notification{
				EventID: "",
				Result: payment.Result{
					MerchantOrderNo: merchant, ProviderTradeNo: tradeNo, ProviderStatus: "TRADE_SUCCESS",
					AmountFen: 100, Currency: "CNY", Paid: true, PaidAt: time.Now().UTC(),
				},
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
		ID: "ppc-ha3", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	order := paymentmodel.PaymentOrder{
		ID: "ord-ha3-1", UserID: user.ID, IdempotencyKey: "idem-ha3-1", MerchantOrderNo: merchant,
		ProductID: "prod-1", ProductName: "算力包", ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: now,
		CreditsMicrocredits: 2_000_000, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusPending, ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, ConfigVersion: cfgRow.ConfigDigest,
		ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, center)
	// 先到非付款通知 WAIT_BUYER_PAY。
	if err := svc.AcceptPaymentNotificationContext(context.Background(), provider.descriptor.ID, cfgRow.ID, http.Header{}, []byte("wait")); err != nil {
		t.Fatalf("non-paid notification failed: %v", err)
	}
	// 后到同交易号真实付款通知 TRADE_SUCCESS，不得因唯一键冲突被丢弃。
	if err := svc.AcceptPaymentNotificationContext(context.Background(), provider.descriptor.ID, cfgRow.ID, http.Header{}, []byte("paid")); err != nil {
		t.Fatalf("paid notification failed: %v", err)
	}
	updated, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		t.Fatalf("GetPaymentOrderByID: ok=%v err=%v", ok, err)
	}
	if updated.Status != paymentdto.PaymentOrderStatusCredited || updated.ProviderTradeNo != tradeNo {
		t.Fatalf("updated = %+v, want credited with tradeNo %s", updated, tradeNo)
	}
	var nonPaidCount int64
	if err := store.Model(&paymentmodel.PaymentNotification{}).
		Where("provider_event_id = ?", "nonpaid:WAIT_BUYER_PAY:"+tradeNo).
		Count(&nonPaidCount).Error; err != nil || nonPaidCount != 1 {
		t.Fatalf("nonPaidCount = %d err=%v, want 1", nonPaidCount, err)
	}
}

// H-A7：日对账遇本地 closed 订单必须先经 pinnedProvider.QueryOrder 二次签名确认，未确认不得登记 closed_order_paid。
func TestReconciliationClosedOrderRequiresSignedQueryConfirmation(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-ha7", Username: "ha7-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchant := "mch-ha7-closed"
	tradeNo := "trade-ha7-closed-1"
	provider := &queryCountProvider{
		raceTestProvider: &raceTestProvider{descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0", Name: "支付宝", CheckoutMode: "redirect",
		}},
		queryRes: payment.Result{MerchantOrderNo: merchant, Paid: false, Closed: true},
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
		ID: "ppc-ha7", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	order := paymentmodel.PaymentOrder{
		ID: "ord-ha7-1", UserID: user.ID, IdempotencyKey: "idem-ha7-1", MerchantOrderNo: merchant,
		ProductID: "prod-1", ProductName: "算力包", ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: now,
		CreditsMicrocredits: 2_000_000, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusClosed, ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, ConfigVersion: cfgRow.ConfigDigest,
		ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, center)
	run := &paymentdto.PaymentReconciliationRun{ID: "run-ha7-1", ProviderID: provider.descriptor.ID, BillDate: "2026-12-25", Kind: "trade_bill"}
	records := []payment.BillRecord{{
		MerchantOrderNo: merchant, ProviderTradeNo: tradeNo, ProviderStatus: "SUCCESS",
		AmountFen: 100, Currency: "CNY", PaidAt: time.Now().UTC(),
	}}

	// 1. 签名查单未确认已支付 -> 记录 credit_failed，绝不写 closed_order_paid 异常。
	items, _, _, failed, err := svc.comparePaymentTradeBill(store, context.Background(), run, time.Now(), records, nil)
	if err != nil {
		t.Fatalf("compare #1: %v", err)
	}
	if provider.queryHits.Load() != 1 || failed != 1 || len(items) != 1 || items[0].Result != "credit_failed" {
		t.Fatalf("compare #1 hits=%d failed=%d items=%+v", provider.queryHits.Load(), failed, items)
	}
	var anomalyCount int64
	if err := store.Model(&paymentmodel.PaymentAnomaly{}).Where("order_id = ?", merchant).Count(&anomalyCount).Error; err != nil || anomalyCount != 0 {
		t.Fatalf("unconfirmed closed order must not create anomaly: count=%d err=%v", anomalyCount, err)
	}

	// 2. 签名查单确认已支付 -> 登记 closed_order_paid 异常。
	provider.queryRes = payment.Result{
		MerchantOrderNo: merchant, ProviderTradeNo: tradeNo, AmountFen: 100, Currency: "CNY", Paid: true, PaidAt: time.Now().UTC(),
	}
	items, _, _, failed, err = svc.comparePaymentTradeBill(store, context.Background(), run, time.Now(), records, nil)
	if err != nil {
		t.Fatalf("compare #2: %v", err)
	}
	if provider.queryHits.Load() != 2 || failed != 1 || len(items) != 1 || items[0].Result != paymentdto.PaymentAnomalyKindClosedOrderPaid {
		t.Fatalf("compare #2 hits=%d failed=%d items=%+v", provider.queryHits.Load(), failed, items)
	}
	if err := store.Model(&paymentmodel.PaymentAnomaly{}).Where("order_id = ? AND kind = ?", merchant, paymentdto.PaymentAnomalyKindClosedOrderPaid).Count(&anomalyCount).Error; err != nil || anomalyCount != 1 {
		t.Fatalf("confirmed closed order must create anomaly: count=%d err=%v", anomalyCount, err)
	}
}

// B-A3 兜底终态 + Refresh 主动履约优先：
// paid_anomaly 终止 30s 查单与 2m 过期关单死循环、不占 5 单上限，且 RefreshPaymentOrderPayContext 优先查单履约并不吐旧二维码。
func TestPaidAnomalyTerminalSkipsPollingExpiryAndFiveOrderQuota(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-ba3-term", Username: "ba3-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchant := "mch-ba3-missing-grp"
	tradeNo := "trade-ba3-1"
	provider := &queryCountProvider{
		raceTestProvider: &raceTestProvider{descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0", Name: "支付宝", CheckoutMode: "redirect",
		}},
		queryRes: payment.Result{
			MerchantOrderNo: merchant, ProviderTradeNo: tradeNo, AmountFen: 1990, Currency: "CNY", Paid: true, PaidAt: time.Now().UTC(),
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
		ID: "ppc-ba3", ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID, PluginVersion: provider.descriptor.PluginVersion,
		Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
	}
	if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
		t.Fatal(err)
	}
	order := paymentmodel.PaymentOrder{
		ID: "ord-ba3-1", UserID: user.ID, IdempotencyKey: "idem-ba3-1", MerchantOrderNo: merchant,
		ProductID: "prod-mem-missing", ProductName: "VIP 月卡", ProductKind: paymentdto.ProductKindMembership, ProductSnapshotAt: "2025-01-01T00:00:00Z",
		CreditsMicrocredits: 1_000_000, MembershipDays: 30, MembershipGroup: "gone-vip",
		AmountFen: 1990, Currency: "CNY", ChargeAmountFen: 1990, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusPending, StockReserved: true,
		CheckoutMode: "redirect", CheckoutValue: "https://old-qr.example.com",
		ProviderID: provider.descriptor.ID, PluginID: provider.descriptor.PluginID,
		PluginVersion: provider.descriptor.PluginVersion, ConfigVersion: cfgRow.ConfigDigest,
		ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, center)

	// 1. RefreshPaymentOrderPayContext 优先查单履约（即使商品不存在/版本变化也不提前拦截），
	// 命中目标组缺失进入 paid_anomaly，返回明确异常提示且绝不吐旧二维码。
	res, err := svc.RefreshPaymentOrderPayContext(context.Background(), user.ID, order.ID)
	if err == nil || !strings.Contains(err.Error(), "异常") || res.QRCode != "" {
		t.Fatalf("RefreshPaymentOrderPayContext = (%+v, %v), want anomaly error and empty QRCode", res, err)
	}
	reloaded, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		t.Fatalf("GetPaymentOrderByID: ok=%v err=%v", ok, err)
	}
	if reloaded.Status != paymentdto.PaymentOrderStatusPaidAnomaly || reloaded.StockReserved || reloaded.ProviderTradeNo != tradeNo {
		t.Fatalf("reloaded = %+v, want paid_anomaly & stock_reserved=false", reloaded)
	}

	// 2. 不占用户 5 单未支付上限。
	activeCount, err := paymentrepository.NewStore(store).CountActiveUnpaidPaymentOrdersByUser(user.ID)
	if err != nil || activeCount != 0 {
		t.Fatalf("activeCount = %d err=%v, want 0", activeCount, err)
	}

	// 3. 30s 查单列表不再包含 paid_anomaly；AdminSyncPaymentOrderContext 直接返回不再调用上游。
	needing, err := paymentrepository.NewStore(store).ListPaymentOrdersNeedingQuery("", 50)
	if err != nil || len(needing) != 0 {
		t.Fatalf("ListPaymentOrdersNeedingQuery = %d err=%v, want 0", len(needing), err)
	}
	hitsBefore := provider.queryHits.Load()
	if _, err := svc.AdminSyncPaymentOrderContext(context.Background(), order.ID); err != nil {
		t.Fatalf("AdminSyncPaymentOrderContext: %v", err)
	}
	if provider.queryHits.Load() != hitsBefore {
		t.Fatalf("AdminSyncPaymentOrderContext must not query upstream for paid_anomaly")
	}

	// 4. 即使订单过期，2m 过期关单队列也不再认领 paid_anomaly；AdminClose 拒绝关闭。
	if err := store.Model(&paymentmodel.PaymentOrder{}).Where("id = ?", order.ID).Update("expires_at", time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)).Error; err != nil {
		t.Fatal(err)
	}
	claims, err := paymentrepository.NewStore(store).ClaimExpiredPaymentOrders(32)
	if err != nil || len(claims) != 0 {
		t.Fatalf("ClaimExpiredPaymentOrders = %d err=%v, want 0", len(claims), err)
	}
	if _, err := svc.AdminClosePaymentOrderContext(context.Background(), order.ID); err == nil {
		t.Fatal("AdminClosePaymentOrderContext must reject paid_anomaly order")
	}
}

// B-A3 源头强保护：删组在 FOR UPDATE 锁事务内检查全部启停会员卡、非 credited 订单（含已过期/已关闭）及未到期会员期；
// 创建会员订单对目标用户组加 FOR SHARE 锁防并发删组。
func TestDeleteUserGroupBlockedByDisabledCardAndNonCreditedOrExpiredOrders(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	admin := usersdto.Actor{ID: "admin-ba3", Role: string(usersdto.UserRoleAdmin)}
	user := usersdto.User{ID: "u-ba3-src", Username: "ba3-src", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	uSvc := usersapp.New(store, usersapp.Deps{
		CountMembershipProductsByGroup:            billingsvc.CountMembershipProductsByGroup,
		CountActiveMembershipPaymentOrdersByGroup: paymentsvc.CountActiveMembershipPaymentOrdersByGroup,
	})
	group, err := uSvc.CreateUserGroup(admin, userssvc.UserGroupRequest{
		Code: "vip-ba3", Name: "VIP测试组", RatioBasisPoints: 10000,
	})
	if err != nil {
		t.Fatalf("CreateUserGroup: %v", err)
	}

	// 1. 停用的会员卡（enabled=false）也必须阻止删组。
	if err := store.Exec(
		`INSERT INTO topup_products (id, name, kind, currency, amount_fen, membership_days, membership_group, enabled, created_at, updated_at)
		 VALUES (?, ?, 'membership', 'CNY', 1990, 30, ?, false, ?, ?)`,
		"prod-disabled-ba3", "停用月卡", group.Code, now, now,
	).Error; err != nil {
		t.Fatal(err)
	}
	if err := uSvc.DeleteUserGroup(admin, group.ID); err == nil {
		t.Fatal("disabled membership card must block DeleteUserGroup")
	}
	if err := store.Exec("DELETE FROM topup_products WHERE id = ?", "prod-disabled-ba3").Error; err != nil {
		t.Fatal(err)
	}

	// 2. 已过期且非 credited 的会员支付订单（含 closed / pending）必须阻止删组（防迟到补单）。
	expiredOrder := paymentmodel.PaymentOrder{
		ID: "ord-ba3-exp", UserID: user.ID, IdempotencyKey: "idem-ba3-exp", MerchantOrderNo: "mch-ba3-exp",
		ProductID: "prod-disabled-ba3", ProductName: "VIP月卡", ProductKind: paymentdto.ProductKindMembership, ProductSnapshotAt: now,
		MembershipDays: 30, MembershipGroup: group.Code, AmountFen: 1990, Currency: "CNY", ChargeAmountFen: 1990, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusClosed, ProviderID: "alipay-page-pay",
		ExpiresAt: time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&expiredOrder).Error; err != nil {
		t.Fatal(err)
	}
	if err := uSvc.DeleteUserGroup(admin, group.ID); err == nil {
		t.Fatal("non-credited expired membership order must block DeleteUserGroup")
	}
	// 转为已入账且已过期后，无任何未完成/未到期引用，才允许删组。
	if err := store.Model(&paymentmodel.PaymentOrder{}).Where("id = ?", expiredOrder.ID).Updates(map[string]any{
		"status":             paymentdto.PaymentOrderStatusCredited,
		"membership_ends_at": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := uSvc.DeleteUserGroup(admin, group.ID); err != nil {
		t.Fatalf("DeleteUserGroup should succeed after all references cleared: %v", err)
	}

	// 3. 目标用户组不存在时，CreatePaymentOrderWithProduct 通过 FOR SHARE 锁校验直接拒绝创建会员订单。
	order := paymentdto.PaymentOrder{
		ID: "ord-ba3-create-missing", UserID: user.ID, IdempotencyKey: "idem-ba3-create-missing", MerchantOrderNo: "mch-ba3-create-missing",
		ProductID: "prod-any", ProductName: "VIP月卡", ProductKind: paymentdto.ProductKindMembership, ProductSnapshotAt: now,
		MembershipDays: 30, MembershipGroup: group.Code, AmountFen: 1990, Currency: "CNY", ChargeAmountFen: 1990, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusCreated, ProviderID: "alipay-page-pay",
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339), CreatedAt: now, UpdatedAt: now,
	}
	if _, err := CreatePaymentOrderWithProduct(store, &order, true, true); err == nil || !strings.Contains(err.Error(), "目标用户组不存在") {
		t.Fatalf("CreatePaymentOrderWithProduct err = %v, want missing user group conflict", err)
	}
}
