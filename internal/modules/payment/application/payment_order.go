package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

const (
	paymentCheckoutTimeout   = 30 * time.Second
	paymentQueryTimeout      = 20 * time.Second
	paymentBackgroundTimeout = 45 * time.Second
)

// CreatePaymentOrderContext 创建支付订单：收银台 Checkout 使用请求 ctx + 显式超时。
func (svc Service) CreatePaymentOrderContext(ctx context.Context, userID string, req paymentsvc.CreatePaymentOrderRequest) (paymentsvc.PaymentOrderCreateResult, error) {
	store := svc.store
	productID := strings.TrimSpace(req.ProductID)
	providerID := strings.TrimSpace(req.ProviderID)
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if productID == "" {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("请选择充值商品"))
	}
	if providerID == "" {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("请选择支付渠道"))
	}
	if idempotencyKey == "" {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("支付幂等标识不能为空"))
	}
	if len(idempotencyKey) > 120 {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("支付幂等标识过长"))
	}

	// 幂等重放先查原单，商品下架、售罄或配置轮换都不能改变已锁定的交易。
	var previous paymentdto.PaymentOrder
	lookup := store.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).Take(&previous).Error
	if lookup == nil {
		return svc.resumePayment(ctx, previous, req)
	}
	if !errors.Is(lookup, gorm.ErrRecordNotFound) {
		return paymentsvc.PaymentOrderCreateResult{}, lookup
	}
	product, found, err := billingsvc.GetPaymentTopupProduct(store, productID)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if !found {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("商品不存在"))
	}
	if product.Membership && strings.EqualFold(product.Currency, "credits") {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("积分购买会员已下线，请使用在线支付"))
	}
	if !product.CanPurchase {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("商品当前不可购买"))
	}
	registry, err := svc.paymentRegistry()
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("未知支付渠道"))
	}
	cfgRow, err := paymentsvc.EnsurePinnedProviderConfig(store, providerID)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if paymentsvc.ConfigNeedsReconfigure(cfgRow, provider.Descriptor()) {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("支付渠道配置与当前插件版本不匹配，请管理员重新保存配置"))
	}
	if !cfgRow.Enabled {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("支付渠道配置未启用"))
	}
	runtimeConfig, err := payment.ParseConfigCipher(cfgRow.ConfigCipher)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if strings.TrimSpace(runtimeConfig["siteOrigin"]) == "" {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("请先在渠道配置中填写服务器公网地址"))
	}
	if err := provider.ValidateConfig(runtimeConfig); err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}

	payFen := product.AmountFen
	if payFen <= 0 {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("商品价格无效"))
	}
	methods, err := payment.MethodsFromConfig(runtimeConfig)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	method, err := payment.ResolvePaymentMethod(methods, req.Method)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	settlementCurrency := payment.SettlementCurrency(runtimeConfig)
	productCurrency := strings.ToUpper(strings.TrimSpace(product.Currency))
	if productCurrency == "" {
		productCurrency = "CNY"
	}
	rateMicros := int64(0)
	if productCurrency != settlementCurrency {
		if rateMicros, err = paymentRateMicrosFromSettings(store); err != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
		}
	}
	chargeAmount, appliedRate, err := payment.ConvertPaymentAmount(payFen, productCurrency, settlementCurrency, rateMicros)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	paymentSetting, err := readNormalizedPaymentSettings(store)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	desc := provider.Descriptor()
	closeAfter := cfgRow.CloseAfterMinutes
	if closeAfter <= 0 {
		closeAfter = 30
	}
	timestamp := kernel.Now()
	expiresAt := time.Now().UTC().Add(time.Duration(closeAfter) * time.Minute).Format(time.RFC3339)
	merchantNo := kernel.PrefixedID("pay")
	order := paymentdto.PaymentOrder{
		ID: kernel.PrefixedID("ord"), UserID: userID, IdempotencyKey: idempotencyKey,
		ProductID: product.ID, ProductName: product.Name, ProductKind: product.Kind, ProductSnapshotAt: product.Snapshot,
		CreditsMicrocredits: product.CreditsMicrocredits,
		StorageBytes:        product.StorageBytes, StorageDurationDays: product.StorageDurationDays,
		MembershipDays: product.MembershipDays, MembershipGroup: product.MembershipGroup,
		AmountFen: payFen, Currency: productCurrency,
		ChargeAmountFen: chargeAmount, ChargeCurrency: settlementCurrency,
		ExchangeRateMicros: appliedRate, PaymentMethod: method,
		Status:     paymentdto.PaymentOrderStatusCreated,
		ProviderID: desc.ID, PluginID: desc.PluginID, PluginVersion: desc.PluginVersion,
		ConfigVersion: cfgRow.ConfigDigest, ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		MerchantOrderNo: merchantNo, ExpiresAt: expiresAt,
		CreatedAt: timestamp, UpdatedAt: timestamp,
	}
	if err := payment.ValidateOrderSnapshot(order); err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	provider, runtimeConfig, _, err = svc.paymentRuntimeForOrder(store, order)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	saved, err := CreatePaymentOrderWithProduct(store, &order, paymentSetting.MembershipSalesEnabled, paymentSetting.StorageSalesEnabled)
	if err != nil {
		if store.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).Take(&previous).Error == nil {
			return svc.resumePayment(ctx, previous, req)
		}
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if saved != nil && saved.ID != order.ID {
		return svc.resumePayment(ctx, *saved, req)
	}

	checkoutCtx, cancelCheckout := context.WithTimeout(ctx, paymentCheckoutTimeout)
	checkout, err := payment.CheckoutPinned(
		checkoutCtx, provider, runtimeConfig, order.ProviderID, order.ProviderConfigID,
		order.MerchantOrderNo, order.ProductName, order.ChargeCurrency, order.PaymentMethod, runtimeConfig["returnUrl"],
		order.ChargeAmountFen, time.Now().UTC().Add(time.Duration(closeAfter)*time.Minute),
	)
	cancelCheckout()
	if err != nil {
		order.Status = paymentdto.PaymentOrderStatusCreateFailed
		order.LastError = err.Error()
		order.UpdatedAt = kernel.Now()
		failedSaved, saveErr := paymentrepository.NewStore(store).SavePaymentOrder(order)
		if saveErr != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(errors.Join(err, saveErr))
		}
		if failedSaved.Status == paymentdto.PaymentOrderStatusCredited {
			return paymentOrderCreateResult(failedSaved), nil
		}
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	order.Status = paymentdto.PaymentOrderStatusPending
	order.CheckoutMode = checkout.Mode
	order.CheckoutValue = checkout.Value
	if !checkout.ExpiresAt.IsZero() {
		order.CheckoutExpiresAt = checkout.ExpiresAt.UTC().Format(time.RFC3339)
	}
	order.UpdatedAt = kernel.Now()
	updatedOrder, saveErr := paymentrepository.NewStore(store).SavePaymentOrder(order)
	if saveErr != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(saveErr)
	}
	if updatedOrder.Status == paymentdto.PaymentOrderStatusCredited {
		return paymentOrderCreateResult(updatedOrder), nil
	}
	if updatedOrder.Status == paymentdto.PaymentOrderStatusClosed {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已关闭"))
	}
	return paymentsvc.PaymentOrderCreateResult{
		OrderID: order.ID, QRCode: checkout.Value, CheckoutMode: checkout.Mode, ProviderID: order.ProviderID,
	}, nil
}

// paymentOrderCreateResult 将已入账订单映射为幂等成功结果（通知先于收银台返回时使用）。
func paymentOrderCreateResult(order paymentdto.PaymentOrder) paymentsvc.PaymentOrderCreateResult {
	return paymentsvc.PaymentOrderCreateResult{
		OrderID: order.ID, QRCode: order.CheckoutValue, CheckoutMode: order.CheckoutMode, ProviderID: order.ProviderID,
	}
}

// resumePayment 重放仅使用原订单；创建中的并发请求不再次调用渠道。
func (svc Service) resumePayment(ctx context.Context, o paymentdto.PaymentOrder, req paymentsvc.CreatePaymentOrderRequest) (paymentsvc.PaymentOrderCreateResult, error) {
	var empty paymentsvc.PaymentOrderCreateResult
	if o.ProductID != strings.TrimSpace(req.ProductID) || o.ProviderID != strings.TrimSpace(req.ProviderID) || (strings.TrimSpace(req.Method) != "" && !strings.EqualFold(strings.TrimSpace(req.Method), o.PaymentMethod)) {
		return empty, paymentUserError(paymentSafe("幂等标识已用于其他支付请求"))
	}
	result := paymentsvc.PaymentOrderCreateResult{OrderID: o.ID, ProviderID: o.ProviderID}
	if o.Status == paymentdto.PaymentOrderStatusCredited {
		return result, nil
	}
	if o.Status == paymentdto.PaymentOrderStatusCreateFailed {
		return svc.RefreshPaymentOrderPayContext(ctx, o.UserID, o.ID)
	}
	if o.Status != paymentdto.PaymentOrderStatusPending {
		return empty, paymentUserError(paymentSafe("订单当前不可重复发起支付"))
	}
	exp, err := time.Parse(time.RFC3339, o.ExpiresAt)
	if err != nil || !exp.After(time.Now()) {
		return empty, paymentUserError(paymentSafe("订单已过期"))
	}
	if err := payment.ValidateOrderSnapshot(o); err != nil {
		return empty, paymentUserError(err)
	}
	if o.ProductKind == paymentdto.ProductKindMembership {
		if err := billingsvc.CheckMembershipSnapshot(svc.store, o.ProductID, o.ProductSnapshotAt); err != nil {
			return empty, paymentUserError(err)
		}
	}
	if _, _, _, err := svc.paymentRuntimeForOrder(svc.store, o); err != nil {
		return empty, paymentUserError(err)
	}
	result.QRCode = o.CheckoutValue
	result.CheckoutMode = o.CheckoutMode
	return result, nil
}

// paymentRuntimeForOrder 严格使用订单钉住的配置版本；禁止回退当前设置。
func (svc Service) paymentRuntimeForOrder(store *gorm.DB, order paymentdto.PaymentOrder) (payment.Provider, payment.Config, *paymentdto.PaymentProviderConfig, error) {
	if strings.TrimSpace(order.ProviderID) == "" {
		return nil, nil, nil, errors.New("订单缺少 ProviderID")
	}
	if strings.TrimSpace(order.ProviderConfigID) == "" {
		return nil, nil, nil, errors.New("订单缺少钉住的支付配置版本")
	}
	row, err := paymentrepository.NewStore(store).GetPaymentProviderConfig(order.ProviderConfigID)
	if err != nil {
		return nil, nil, nil, err
	}
	if row == nil {
		return nil, nil, nil, errors.New("订单钉住的支付配置版本不存在")
	}
	if row.ProviderID != order.ProviderID {
		return nil, nil, nil, errors.New("订单与支付配置 Provider 不一致")
	}
	if strings.TrimSpace(order.PluginID) == "" || strings.TrimSpace(order.PluginVersion) == "" {
		return nil, nil, nil, errors.New("订单缺少插件版本钉住信息")
	}
	if strings.TrimSpace(row.PluginID) == "" || strings.TrimSpace(row.PluginVersion) == "" {
		return nil, nil, nil, errors.New("支付配置缺少插件版本信息")
	}
	if row.PluginID != order.PluginID {
		return nil, nil, nil, errors.New("订单与支付配置 Plugin 不一致")
	}
	if row.PluginVersion != order.PluginVersion {
		return nil, nil, nil, errors.New("订单与支付配置 PluginVersion 不一致")
	}
	if order.ProviderConfigVersion <= 0 || row.Version != order.ProviderConfigVersion || strings.TrimSpace(order.ConfigVersion) == "" || row.ConfigDigest != order.ConfigVersion {
		return nil, nil, nil, errors.New("订单与支付配置 Version 不一致")
	}
	registry, err := svc.paymentRegistry()
	if err != nil {
		return nil, nil, nil, err
	}
	provider, config, err := payment.RuntimeFromPinned(registry, order.ProviderID, row.ConfigCipher)
	if err != nil {
		return nil, nil, nil, err
	}
	desc := provider.Descriptor()
	if desc.PluginID != order.PluginID || desc.PluginVersion != order.PluginVersion {
		return nil, nil, nil, errors.New("支付插件版本与订单钉住版本不一致")
	}
	return provider, config, row, nil
}

// RefreshPaymentOrderPayContext 主动查单并重新获取收银台参数，查单/Checkout 均使用请求 ctx + 超时。
func (svc Service) RefreshPaymentOrderPayContext(ctx context.Context, userID, orderID string) (paymentsvc.PaymentOrderCreateResult, error) {
	store := svc.store
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(orderID)
	if err != nil || !ok {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单不存在"))
	}
	if order.UserID != userID {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("无权访问该订单"))
	}
	if order.Status == paymentdto.PaymentOrderStatusCredited {
		return paymentOrderCreateResult(order), nil
	}
	if order.Status != paymentdto.PaymentOrderStatusPending && order.Status != paymentdto.PaymentOrderStatusCreateFailed {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单状态不可支付"))
	}
	if err := payment.ValidateOrderSnapshot(order); err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if order.ProductKind == paymentdto.ProductKindMembership {
		if err := billingsvc.CheckMembershipSnapshot(store, order.ProductID, order.ProductSnapshotAt); err != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
		}
	}
	if order.ExpiresAt != "" {
		if exp, parseErr := time.Parse(time.RFC3339, order.ExpiresAt); parseErr == nil && !exp.After(time.Now().UTC()) {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已过期"))
		}
	}
	provider, config, cfgRow, err := svc.paymentRuntimeForOrder(store, order)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	queryCtx, cancelQuery := context.WithTimeout(ctx, paymentQueryTimeout)
	result, queryErr := provider.QueryOrder(queryCtx, config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	cancelQuery()
	paidCtxResult := func(result payment.Result) error {
		if err := validatePaidQueryResult(order, result); err != nil {
			return err
		}
		if result.Paid {
			if err := payment.FulfillPaymentOrder(store, order.MerchantOrderNo, strings.TrimSpace(result.ProviderTradeNo), "refresh-query", paymentNotifyPaidAt(result.PaidAt)); err != nil {
				return err
			}
		}
		return nil
	}
	if queryErr == nil {
		if err := paidCtxResult(result); err != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
		}
		if result.Paid {
			updated, ok, readErr := paymentrepository.NewStore(store).GetPaymentOrderByID(order.ID)
			if readErr != nil || !ok {
				return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("刷新后读取订单失败"))
			}
			return paymentsvc.PaymentOrderCreateResult{OrderID: updated.ID, QRCode: updated.CheckoutValue, CheckoutMode: updated.CheckoutMode, ProviderID: updated.ProviderID}, nil
		}
		if result.Closed {
			if closeErr := paymentsvc.MarkPaymentOrderClosed(store, order.ID); closeErr != nil {
				return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(closeErr)
			}
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已关闭"))
		}
	} else if !errors.Is(queryErr, payment.ErrOrderNotFound) {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("刷新收银台前查单失败，请稍后重试"))
	}
	expiresAt := time.Now().UTC().Add(30 * time.Minute)
	if cfgRow.CloseAfterMinutes > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(cfgRow.CloseAfterMinutes) * time.Minute)
	}
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单缺少实收金额快照"))
	}
	checkoutCtx, cancelCheckout := context.WithTimeout(ctx, paymentCheckoutTimeout)
	checkout, err := payment.CheckoutPinned(
		checkoutCtx, provider, config, order.ProviderID, order.ProviderConfigID,
		order.MerchantOrderNo, order.ProductName, order.ChargeCurrency, order.PaymentMethod, config["returnUrl"],
		order.ChargeAmountFen, expiresAt,
	)
	cancelCheckout()
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	order.Status = paymentdto.PaymentOrderStatusPending
	order.CheckoutMode = checkout.Mode
	order.CheckoutValue = checkout.Value
	if !checkout.ExpiresAt.IsZero() {
		order.CheckoutExpiresAt = checkout.ExpiresAt.UTC().Format(time.RFC3339)
	}
	order.UpdatedAt = kernel.Now()
	saved, saveErr := paymentrepository.NewStore(store).SavePaymentOrder(order)
	if saveErr != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(saveErr)
	}
	if saved.Status == paymentdto.PaymentOrderStatusCredited {
		return paymentOrderCreateResult(saved), nil
	}
	if saved.Status == paymentdto.PaymentOrderStatusClosed {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已关闭"))
	}
	return paymentsvc.PaymentOrderCreateResult{OrderID: order.ID, QRCode: checkout.Value, CheckoutMode: checkout.Mode, ProviderID: order.ProviderID}, nil
}

func (svc Service) GetPaymentOrderForUser(userID, orderID string) (paymentdto.PaymentOrder, error) {
	store := svc.store
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(orderID)
	if err != nil {
		return paymentdto.PaymentOrder{}, paymentUserError(err)
	}
	if !ok {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("订单不存在"))
	}
	if order.UserID != userID {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("无权访问该订单"))
	}
	order.NotifyRaw = ""
	order.CheckoutValue = ""
	return order, nil
}

func (svc Service) UserCreditsSummary(userID string) (paymentsvc.UserCreditsSummaryView, error) {
	store := svc.store
	exists, err := userssvc.UserExists(store, userID)
	if err != nil || !exists {
		return paymentsvc.UserCreditsSummaryView{}, errors.New("用户不存在")
	}
	credits, _ := billingsvc.AvailableCredits(store, userID)
	rewards, _ := billingsvc.PublicCreditRewards(store, userID)
	return paymentsvc.UserCreditsSummaryView{
		Credits:                  credits,
		SignupBonusMicrocredits:  rewards.SignupBonusMicrocredits,
		CheckinBonusMicrocredits: rewards.CheckinBonusMicrocredits,
		CheckedInToday:           rewards.CheckedInToday,
	}, nil
}

func (svc Service) ListEnabledPaymentProviders() ([]paymentsvc.EnabledPaymentProvider, error) {
	store := svc.store
	registry, err := svc.paymentRegistry()
	if err != nil {
		return nil, err
	}
	out := make([]paymentsvc.EnabledPaymentProvider, 0)
	for _, desc := range registry.Descriptors() {
		cfg, err := paymentrepository.NewStore(store).LatestPaymentProviderConfig(desc.ID)
		if err != nil {
			return nil, err
		}
		if cfg == nil || !cfg.Enabled || strings.TrimSpace(cfg.ConfigCipher) == "" {
			continue
		}
		values, err := payment.ParseConfigCipher(cfg.ConfigCipher)
		if err != nil {
			continue
		}
		methods, err := payment.MethodsFromConfig(values)
		if err != nil {
			return nil, err
		}
		out = append(out, paymentsvc.EnabledPaymentProvider{
			ProviderID: desc.ID, PluginID: desc.PluginID, Version: desc.PluginVersion,
			Name: desc.Name, Icon: desc.Icon, CheckoutMode: desc.CheckoutMode,
			Enabled: true, ConfigID: cfg.ID, CloseAfterMinutes: cfg.CloseAfterMinutes,
			SettlementCurrency: payment.SettlementCurrency(values), Methods: methods,
			RequiresReconfigure: paymentsvc.ConfigNeedsReconfigure(cfg, desc),
		})
	}
	return out, nil
}
