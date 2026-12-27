package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

const (
	paymentCheckoutTimeout        = 30 * time.Second
	paymentQueryTimeout           = 20 * time.Second
	paymentBackgroundTimeout      = 45 * time.Second
	maxActivePaymentOrdersPerUser = 5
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
	previous, foundPrevious, lookup := paymentrepository.NewStore(store).GetPaymentOrderByUserIdempotency(userID, idempotencyKey)
	if lookup != nil {
		return paymentsvc.PaymentOrderCreateResult{}, lookup
	}
	if foundPrevious {
		return svc.resumePayment(ctx, previous, req)
	}
	// 单用户活跃未支付订单上限在 CreatePaymentOrderWithProduct 事务内锁定用户行后复核，
	// 见 purchase.go；此处不再做无锁预检，避免并发下单绕过上限。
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
	desc := provider.Descriptor()
	methods, err := payment.MethodsFromConfig(runtimeConfig, desc)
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
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("商品缺少币种配置"))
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
	closeAfter := cfgRow.CloseAfterMinutes
	if closeAfter <= 0 {
		closeAfter = payment.ExpiryPolicyForDescriptor(desc).DefaultMinutes
	}
	timestamp := paymentNowUTC()
	expiresAtTime := time.Now().UTC().Add(time.Duration(closeAfter) * time.Minute)
	expiresAt := expiresAtTime.Format(time.RFC3339)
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
		if replayed, ok, lookupErr := paymentrepository.NewStore(store).GetPaymentOrderByUserIdempotency(userID, idempotencyKey); lookupErr == nil && ok {
			return svc.resumePayment(ctx, replayed, req)
		}
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if saved != nil && saved.ID != order.ID {
		return svc.resumePayment(ctx, *saved, req)
	}

	checkoutDeadlineBefore := time.Now().UTC()
	if !expiresAtTime.After(checkoutDeadlineBefore) {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已过期"))
	}
	checkoutCtx, cancelCheckout := context.WithTimeout(ctx, paymentCheckoutTimeout)
	checkout, err := payment.CheckoutPinned(
		checkoutCtx, provider, runtimeConfig, order.ProviderID, order.ProviderConfigID,
		order.MerchantOrderNo, order.ProductName, order.ChargeCurrency, order.PaymentMethod, runtimeConfig["returnUrl"],
		order.ChargeAmountFen, expiresAtTime,
	)
	cancelCheckout()
	if err != nil {
		// 渠道明确拒绝（未产生上游交易）：立即关单并在同一事务返还库存/限购占用，不进入 30 分钟 create_failed 占用态。
		if checkoutRejectedBeforeSubmit(err) {
			if closeErr := paymentsvc.MarkPaymentOrderClosedWithStatus(store, order.ID, "create_rejected"); closeErr != nil {
				return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(errors.Join(err, closeErr))
			}
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
		}
		order.Status = paymentdto.PaymentOrderStatusCreateFailed
		order.LastError = paymentsvc.TruncatePaymentError(err)
		order.UpdatedAt = paymentNowUTC()
		failedSaved, saveErr := paymentrepository.NewStore(store).SavePaymentOrder(order)
		if saveErr != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(errors.Join(err, saveErr))
		}
		if failedSaved.Status == paymentdto.PaymentOrderStatusCredited {
			return paymentOrderCreateResult(failedSaved), nil
		}
		if failedSaved.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
		}
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	// 创建收银台后复核到期边界：渠道返回更短期限或等待期间订单已过期都不得落库为 pending，绝不延长订单期限。
	nowAfterCheckout := time.Now().UTC()
	checkoutDeadline, deadlineErr := paymentCheckoutDeadline(expiresAtTime, checkout.ExpiresAt, nowAfterCheckout)
	if deadlineErr != nil {
		order.Status = paymentdto.PaymentOrderStatusCreateFailed
		order.LastError = paymentsvc.TruncatePaymentError(deadlineErr)
		order.UpdatedAt = nowAfterCheckout.Format(time.RFC3339)
		failedSaved, saveErr := paymentrepository.NewStore(store).SavePaymentOrder(order)
		if saveErr != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(errors.Join(deadlineErr, saveErr))
		}
		if failedSaved.Status == paymentdto.PaymentOrderStatusCredited {
			return paymentOrderCreateResult(failedSaved), nil
		}
		if failedSaved.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
		}
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(deadlineErr)
	}
	updatedOrder, saveErr := activatePaymentOrderTx(store, order, checkout, checkoutDeadline, nowAfterCheckout)
	if saveErr != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(saveErr)
	}
	if updatedOrder.Status == paymentdto.PaymentOrderStatusCredited {
		return paymentOrderCreateResult(updatedOrder), nil
	}
	if updatedOrder.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
	}
	if updatedOrder.Status == paymentdto.PaymentOrderStatusClosed {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已关闭"))
	}
	return paymentsvc.PaymentOrderCreateResult{
		OrderID: order.ID, QRCode: updatedOrder.CheckoutValue, CheckoutMode: updatedOrder.CheckoutMode, ProviderID: order.ProviderID,
	}, nil
}

// paymentOrderCreateResult 将已入账订单映射为幂等成功结果（通知先于收银台返回时使用）。
func paymentOrderCreateResult(order paymentdto.PaymentOrder) paymentsvc.PaymentOrderCreateResult {
	return paymentsvc.PaymentOrderCreateResult{
		OrderID: order.ID, QRCode: order.CheckoutValue, CheckoutMode: order.CheckoutMode, ProviderID: order.ProviderID,
	}
}

// resumePayment 重放仅使用原订单；创建中的并发请求不再次调用渠道。
// 在用户行锁事务内重读订单统一幂等、状态转换与期限复核：pending 同时检查 ExpiresAt 与较短 CheckoutExpiresAt；
// create_failed 走 RefreshPaymentOrderPayContext 重新查单/收银台并复核五单准入。
func (svc Service) resumePayment(ctx context.Context, o paymentdto.PaymentOrder, req paymentsvc.CreatePaymentOrderRequest) (paymentsvc.PaymentOrderCreateResult, error) {
	var empty paymentsvc.PaymentOrderCreateResult
	if o.ProductID != strings.TrimSpace(req.ProductID) || o.ProviderID != strings.TrimSpace(req.ProviderID) || (strings.TrimSpace(req.Method) != "" && !strings.EqualFold(strings.TrimSpace(req.Method), o.PaymentMethod)) {
		return empty, paymentUserError(paymentSafe("幂等标识已用于其他支付请求"))
	}
	result := paymentsvc.PaymentOrderCreateResult{OrderID: o.ID, ProviderID: o.ProviderID}
	now := time.Now().UTC()
	var current paymentdto.PaymentOrder
	if err := svc.store.Transaction(func(tx *gorm.DB) error {
		locked, lockErr := lockPaymentOrderForResumeTx(tx, o.UserID, o.ID, now, paymentOrderCheckExpiresAt)
		if lockErr != nil {
			return lockErr
		}
		// 重放 pending 会直接返回已保存收银台，必须同时满足订单期限与较短收银台期限。
		if locked.Status == paymentdto.PaymentOrderStatusPending {
			deadline, deadlineErr := paymentOrderEffectiveDeadline(locked)
			if deadlineErr != nil {
				return paymentUserError(deadlineErr)
			}
			if !deadline.After(now) {
				return paymentUserError(paymentSafe("订单已过期"))
			}
		}
		current = locked
		return nil
	}); err != nil {
		return empty, err
	}
	switch current.Status {
	case paymentdto.PaymentOrderStatusCredited:
		return result, nil
	case paymentdto.PaymentOrderStatusCreateFailed:
		return svc.RefreshPaymentOrderPayContext(ctx, o.UserID, o.ID)
	case paymentdto.PaymentOrderStatusPending:
	default:
		return empty, paymentUserError(paymentSafe("订单当前不可重复发起支付"))
	}
	if err := payment.ValidateOrderSnapshot(current); err != nil {
		return empty, paymentUserError(err)
	}
	if current.ProductKind == paymentdto.ProductKindMembership {
		if err := billingsvc.CheckMembershipSnapshot(svc.store, current.ProductID, current.ProductSnapshotAt); err != nil {
			return empty, paymentUserError(err)
		}
	}
	if _, _, _, err := svc.paymentRuntimeForOrder(svc.store, current); err != nil {
		return empty, paymentUserError(err)
	}
	result.QRCode = current.CheckoutValue
	result.CheckoutMode = current.CheckoutMode
	return result, nil
}

// paymentRuntimeForOrder 严格使用订单钉住的配置版本与插件版本；禁止回退当前设置或静默改用新插件履约。
// 版本/配置钉住信息不一致属于明确业务冲突（409），不按内部错误处理。
func (svc Service) paymentRuntimeForOrder(store *gorm.DB, order paymentdto.PaymentOrder) (payment.Provider, payment.Config, *paymentmodel.PaymentProviderConfig, error) {
	if strings.TrimSpace(order.ProviderID) == "" {
		return nil, nil, nil, kernel.Conflict("订单缺少支付渠道信息")
	}
	if strings.TrimSpace(order.ProviderConfigID) == "" {
		return nil, nil, nil, kernel.Conflict("订单缺少钉住的支付配置版本")
	}
	row, err := paymentrepository.NewStore(store).GetPaymentProviderConfig(order.ProviderConfigID)
	if err != nil {
		return nil, nil, nil, err
	}
	if row == nil {
		return nil, nil, nil, kernel.Conflict("订单钉住的支付配置版本不存在")
	}
	if row.ProviderID != order.ProviderID {
		return nil, nil, nil, kernel.Conflict("订单与支付配置 Provider 不一致")
	}
	if strings.TrimSpace(order.PluginID) == "" || strings.TrimSpace(order.PluginVersion) == "" {
		return nil, nil, nil, kernel.Conflict("订单缺少插件版本钉住信息")
	}
	if strings.TrimSpace(row.PluginID) == "" || strings.TrimSpace(row.PluginVersion) == "" {
		return nil, nil, nil, kernel.Conflict("支付配置缺少插件版本信息")
	}
	if row.PluginID != order.PluginID {
		return nil, nil, nil, kernel.Conflict("订单与支付配置 Plugin 不一致")
	}
	if row.PluginVersion != order.PluginVersion {
		return nil, nil, nil, kernel.Conflict("订单与支付配置 PluginVersion 不一致")
	}
	if order.ProviderConfigVersion <= 0 || row.Version != order.ProviderConfigVersion || strings.TrimSpace(order.ConfigVersion) == "" || row.ConfigDigest != order.ConfigVersion {
		return nil, nil, nil, kernel.Conflict("订单与支付配置 Version 不一致")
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
	// 订单钉住的插件标识与版本必须与当前运行时完全一致，禁止热升级后静默改用新插件履约旧单。
	if strings.TrimSpace(desc.PluginID) != strings.TrimSpace(order.PluginID) {
		return nil, nil, nil, kernel.Conflict("支付插件与订单钉住插件不一致")
	}
	if strings.TrimSpace(desc.PluginVersion) != strings.TrimSpace(order.PluginVersion) {
		return nil, nil, nil, kernel.Conflict("支付插件版本与订单钉住版本不一致，请保留原订单并等待原插件版本恢复")
	}
	return provider, config, row, nil
}

// RefreshPaymentOrderPayContext 主动查单并重新获取收银台参数，查单/Checkout 均使用请求 ctx + 超时。
// 刷新沿用原订单期限，绝不以刷新时刻重新计算并回写 expiresAt 导致订单无限延长。
func (svc Service) RefreshPaymentOrderPayContext(ctx context.Context, userID, orderID string) (paymentsvc.PaymentOrderCreateResult, error) {
	store := svc.store
	// 预检：在用户行锁事务内统一复核归属、状态、订单期限与五单准入，避免 create_failed 恢复超限仍调用渠道。
	var order paymentdto.PaymentOrder
	if err := store.Transaction(func(tx *gorm.DB) error {
		locked, lockErr := lockPaymentOrderForResumeTx(tx, userID, orderID, time.Now().UTC(), paymentOrderCheckExpiresAt)
		if lockErr != nil {
			return lockErr
		}
		order = locked
		return nil
	}); err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, err
	}
	if order.Status == paymentdto.PaymentOrderStatusCredited {
		return paymentOrderCreateResult(order), nil
	}
	if order.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
	}
	if order.Status == paymentdto.PaymentOrderStatusCreated {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单正在创建中，请稍后重试"))
	}
	if err := payment.ValidateOrderSnapshot(order); err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	orderExpiresAt, err := paymentOrderExpiresAt(order)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if !orderExpiresAt.After(time.Now().UTC()) {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已过期"))
	}
	provider, config, _, err := svc.paymentRuntimeForOrder(store, order)
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	// 先主动查单并优先尝试履约，避免已付款订单因商品变更被提前拦截而无法完成补单。
	queryCtx, cancelQuery := context.WithTimeout(ctx, paymentQueryTimeout)
	result, queryErr := provider.QueryOrder(queryCtx, config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	cancelQuery()
	if queryErr == nil {
		if err := validatePaidQueryResult(order, result); err != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
		}
		if result.Paid {
			fulfillRes, fulfillErr := payment.FulfillPaymentOrderResult(store, order.MerchantOrderNo, strings.TrimSpace(result.ProviderTradeNo), "refresh-query", paymentNotifyPaidAt(result.PaidAt))
			if fulfillErr != nil {
				return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(fulfillErr)
			}
			if !fulfillRes.Credited {
				return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
			}
			updated, ok, readErr := paymentrepository.NewStore(store).GetPaymentOrderByID(order.ID)
			if readErr != nil || !ok {
				return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("刷新后读取订单失败"))
			}
			if updated.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
				return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
			}
			return paymentOrderCreateResult(updated), nil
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
	// 确认渠道侧未支付、准备重新拉起收银台前才校验会员商品版本快照。
	if order.ProductKind == paymentdto.ProductKindMembership {
		if err := billingsvc.CheckMembershipSnapshot(store, order.ProductID, order.ProductSnapshotAt); err != nil {
			return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
		}
	}
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单缺少实收金额快照"))
	}
	// 收银台刷新沿用原订单期限，绝不以刷新时刻重新计算并回写 expiresAt 导致订单无限延长。
	if !orderExpiresAt.After(time.Now().UTC()) {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已过期"))
	}
	checkoutCtx, cancelCheckout := context.WithTimeout(ctx, paymentCheckoutTimeout)
	checkout, err := payment.CheckoutPinned(
		checkoutCtx, provider, config, order.ProviderID, order.ProviderConfigID,
		order.MerchantOrderNo, order.ProductName, order.ChargeCurrency, order.PaymentMethod, config["returnUrl"],
		order.ChargeAmountFen, orderExpiresAt,
	)
	cancelCheckout()
	if err != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(err)
	}
	// 创建收银台后复核到期边界：订单期限与新收银台期限（不晚于订单期限）都必须仍在未来。
	nowAfterCheckout := time.Now().UTC()
	checkoutDeadline, deadlineErr := paymentCheckoutDeadline(orderExpiresAt, checkout.ExpiresAt, nowAfterCheckout)
	if deadlineErr != nil {
		// 新收银台已过期或订单已到期：保留原状态，不写入过期收银台。
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(deadlineErr)
	}
	saved, saveErr := activatePaymentOrderTx(store, order, checkout, checkoutDeadline, nowAfterCheckout)
	if saveErr != nil {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(saveErr)
	}
	if saved.Status == paymentdto.PaymentOrderStatusCredited {
		return paymentOrderCreateResult(saved), nil
	}
	if saved.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
	}
	if saved.Status == paymentdto.PaymentOrderStatusClosed {
		return paymentsvc.PaymentOrderCreateResult{}, paymentUserError(paymentSafe("订单已关闭"))
	}
	return paymentsvc.PaymentOrderCreateResult{OrderID: saved.ID, QRCode: saved.CheckoutValue, CheckoutMode: saved.CheckoutMode, ProviderID: saved.ProviderID}, nil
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
		return paymentsvc.UserCreditsSummaryView{}, kernel.NotFound("用户不存在")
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
		methods, err := payment.MethodsFromConfig(values, desc)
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

// checkoutRejectedBeforeSubmit 仅当渠道/插件明确返回非临时业务拒绝（ProviderError 且 !Temporary）时为真：
// 超时、进程异常、响应无效等 Temporary 错误以及 ctx 取消可能已在上游建单，必须保留 create_failed 供查单/重试收敛。
func checkoutRejectedBeforeSubmit(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var providerErr *payment.ProviderError
	return errors.As(err, &providerErr) && !providerErr.Temporary
}
