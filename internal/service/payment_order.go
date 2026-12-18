package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/payment"
	"mfncanvas/internal/service/secret"
)

type PaymentOrderCreateResult struct {
	OrderID      string `json:"orderId"`
	QRCode       string `json:"qrCode"`
	CheckoutMode string `json:"checkoutMode,omitempty"`
	ProviderID   string `json:"providerId,omitempty"`
}

type CreatePaymentOrderRequest struct {
	ProductID      string `json:"productId"`
	ProviderID     string `json:"providerId"`
	Method         string `json:"method"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func paymentUserError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(interface{ SafeMessage() string }); ok {
		return err
	}
	return safeMessageError{message: err.Error()}
}

func CreatePaymentOrder(userID string, req CreatePaymentOrderRequest) (PaymentOrderCreateResult, error) {
	productID := strings.TrimSpace(req.ProductID)
	providerID := strings.TrimSpace(req.ProviderID)
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if productID == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("请选择充值商品"))
	}
	if providerID == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("请选择支付渠道"))
	}
	if idempotencyKey == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("支付幂等标识不能为空"))
	}
	if len(idempotencyKey) > 120 {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("支付幂等标识过长"))
	}

	product, err := repository.GetTopupProduct(productID)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if product == nil {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("商品不存在"))
	}
	decorated := DecorateTopupProducts([]model.TopupProduct{*product}, time.Now())
	product = &decorated[0]
	if product.Kind == model.TopupProductKindMembership && strings.EqualFold(product.Currency, "credits") {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("积分购买会员已下线，请使用在线支付"))
	}
	if !product.CanPurchase {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("商品当前不可购买"))
	}
	registry, err := payment.DefaultRegistry()
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("未知支付渠道"))
	}
	cfgRow, err := ensurePinnedProviderConfig(providerID)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if !cfgRow.Enabled {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("支付渠道配置未启用"))
	}
	runtimeConfig, err := payment.ParseConfigCipher(cfgRow.ConfigCipher)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if strings.TrimSpace(runtimeConfig["siteOrigin"]) == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("请先在渠道配置中填写服务器公网地址"))
	}
	if err := provider.ValidateConfig(runtimeConfig); err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}

	payFen := int64(product.AmountFen)
	if payFen <= 0 {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("商品价格无效"))
	}
	methods, err := payment.MethodsFromConfig(runtimeConfig)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	method, err := payment.ResolvePaymentMethod(methods, req.Method)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	settlementCurrency := payment.SettlementCurrency(runtimeConfig)
	productCurrency := strings.ToUpper(strings.TrimSpace(product.Currency))
	if productCurrency == "" {
		productCurrency = "CNY"
	}
	rateMicros := int64(0)
	if productCurrency != settlementCurrency {
		if rateMicros, err = paymentRateMicrosFromSettings(); err != nil {
			return PaymentOrderCreateResult{}, paymentUserError(err)
		}
	}
	chargeAmount, appliedRate, err := payment.ConvertPaymentAmount(payFen, productCurrency, settlementCurrency, rateMicros)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	paymentSetting := normalizePrivatePaymentSetting(settings.Private.Payment)
	desc := provider.Descriptor()
	closeAfter := cfgRow.CloseAfterMinutes
	if closeAfter <= 0 {
		closeAfter = 30
	}
	timestamp := now()
	expiresAt := time.Now().UTC().Add(time.Duration(closeAfter) * time.Minute).Format(time.RFC3339)
	merchantNo := newID("pay")
	order := model.PaymentOrder{
		ID: newID("ord"), UserID: userID, IdempotencyKey: idempotencyKey,
		ProductID: product.ID, ProductName: product.Name, ProductKind: string(product.Kind),
		Credits: model.MicroToCredits(product.CreditsMicrocredits), CreditsMicrocredits: product.CreditsMicrocredits,
		StorageBytes: product.StorageBytes, StorageDurationDays: product.StorageDurationDays,
		MembershipDays: product.MembershipDays, MembershipGroup: product.MembershipGroup,
		AmountFen: payFen, Currency: productCurrency,
		ChargeAmountFen: chargeAmount, ChargeCurrency: settlementCurrency,
		ExchangeRateMicros: appliedRate, PaymentMethod: method,
		Status:     model.PaymentOrderStatusCreated,
		ProviderID: desc.ID, PluginID: desc.PluginID, PluginVersion: desc.PluginVersion,
		ConfigVersion: cfgRow.ConfigDigest, ProviderConfigID: cfgRow.ID, ProviderConfigVersion: cfgRow.Version,
		MerchantOrderNo: merchantNo, ExpiresAt: expiresAt,
		CreatedAt: timestamp, UpdatedAt: timestamp,
	}
	if product.Kind == model.TopupProductKindMembership {
		order.CreditsMicrocredits = product.CreditsMicrocredits
		order.Credits = model.MicroToCredits(product.CreditsMicrocredits)
	}
	saved, err := repository.CreatePaymentOrderWithProduct(&order, paymentSetting)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if saved != nil {
		order = *saved
	}
	if order.ProductID != productID || order.ProviderID != providerID {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("支付幂等标识已用于不同的商品或支付渠道"))
	}
	if strings.TrimSpace(order.CheckoutValue) != "" &&
		order.Status != model.PaymentOrderStatusCreateFailed &&
		order.Status != model.PaymentOrderStatusCreated {
		return PaymentOrderCreateResult{
			OrderID: order.ID, QRCode: order.CheckoutValue,
			CheckoutMode: order.CheckoutMode, ProviderID: order.ProviderID,
		}, nil
	}

	checkout, err := payment.CheckoutPinned(
		context.Background(), provider, runtimeConfig, order.ProviderID, order.ProviderConfigID,
		order.MerchantOrderNo, order.ProductName, order.ChargeCurrency, order.PaymentMethod, runtimeConfig["returnUrl"],
		order.ChargeAmountFen, time.Now().UTC().Add(time.Duration(closeAfter)*time.Minute),
	)
	if err != nil {
		order.Status = model.PaymentOrderStatusCreateFailed
		order.LastError = err.Error()
		order.UpdatedAt = now()
		_, _ = repository.SavePaymentOrder(order)
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	order.Status = model.PaymentOrderStatusPending
	order.CheckoutMode = checkout.Mode
	order.CheckoutValue = checkout.Value
	if !checkout.ExpiresAt.IsZero() {
		order.CheckoutExpiresAt = checkout.ExpiresAt.UTC().Format(time.RFC3339)
	}
	order.UpdatedAt = now()
	_, _ = repository.SavePaymentOrder(order)
	return PaymentOrderCreateResult{
		OrderID: order.ID, QRCode: checkout.Value, CheckoutMode: checkout.Mode, ProviderID: order.ProviderID,
	}, nil
}

func ensurePinnedProviderConfig(providerID string) (*model.PaymentProviderConfig, error) {
	cfg, err := repository.LatestPaymentProviderConfig(providerID)
	if err != nil {
		return nil, err
	}
	if cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
		return nil, errors.New("支付配置版本未就绪，请先在后台按渠道保存支付配置")
	}
	return cfg, nil
}

// paymentRuntimeForOrder 严格使用订单钉住的配置版本；禁止回退当前设置。
func paymentRuntimeForOrder(order model.PaymentOrder) (payment.Provider, payment.Config, *model.PaymentProviderConfig, error) {
	if strings.TrimSpace(order.ProviderID) == "" {
		return nil, nil, nil, errors.New("订单缺少 ProviderID")
	}
	if strings.TrimSpace(order.ProviderConfigID) == "" {
		return nil, nil, nil, errors.New("订单缺少钉住的支付配置版本")
	}
	row, err := repository.GetPaymentProviderConfig(order.ProviderConfigID)
	if err != nil {
		return nil, nil, nil, err
	}
	if row == nil {
		return nil, nil, nil, errors.New("订单钉住的支付配置版本不存在")
	}
	if row.ProviderID != order.ProviderID {
		return nil, nil, nil, errors.New("订单与支付配置 Provider 不一致")
	}
	if order.PluginID != "" && row.PluginID != "" && row.PluginID != order.PluginID {
		return nil, nil, nil, errors.New("订单与支付配置 Plugin 不一致")
	}
	if order.PluginVersion != "" && row.PluginVersion != "" && row.PluginVersion != order.PluginVersion {
		return nil, nil, nil, errors.New("订单与支付配置 PluginVersion 不一致")
	}
	if order.ProviderConfigVersion != 0 && row.Version != order.ProviderConfigVersion {
		return nil, nil, nil, errors.New("订单与支付配置 Version 不一致")
	}
	provider, config, err := payment.RuntimeFromPinned(order.ProviderID, row.ConfigCipher)
	if err != nil {
		return nil, nil, nil, err
	}
	return provider, config, row, nil
}

func RefreshPaymentOrderPay(userID, orderID string) (PaymentOrderCreateResult, error) {
	order, ok, err := repository.GetPaymentOrderByID(orderID)
	if err != nil || !ok {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("订单不存在"))
	}
	if order.UserID != userID {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("无权访问该订单"))
	}
	if order.Status != model.PaymentOrderStatusPending && order.Status != model.PaymentOrderStatusCreateFailed {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("订单状态不可支付"))
	}
	if order.ExpiresAt != "" {
		if exp, parseErr := time.Parse(time.RFC3339, order.ExpiresAt); parseErr == nil && !exp.After(time.Now().UTC()) {
			return PaymentOrderCreateResult{}, paymentUserError(errors.New("订单已过期"))
		}
	}
	provider, config, cfgRow, err := paymentRuntimeForOrder(order)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	result, queryErr := provider.QueryOrder(context.Background(), config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if queryErr == nil {
		if strings.TrimSpace(result.MerchantOrderNo) != "" && result.MerchantOrderNo != order.MerchantOrderNo {
			return PaymentOrderCreateResult{}, paymentUserError(errors.New("支付凭证与订单不一致"))
		}
		if result.Paid {
			if err := FulfillPaymentOrder(order.MerchantOrderNo, result.ProviderTradeNo, "refresh-query", paymentNotifyPaidAt(result.PaidAt)); err != nil {
				return PaymentOrderCreateResult{}, paymentUserError(err)
			}
			updated, _, _ := repository.GetPaymentOrderByID(order.ID)
			return PaymentOrderCreateResult{OrderID: updated.ID, QRCode: updated.CheckoutValue, CheckoutMode: updated.CheckoutMode, ProviderID: updated.ProviderID}, nil
		}
		if result.Closed {
			_ = markPaymentOrderClosed(order.ID)
			return PaymentOrderCreateResult{}, paymentUserError(errors.New("订单已关闭"))
		}
	} else if !errors.Is(queryErr, payment.ErrOrderNotFound) {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("刷新收银台前查单失败，请稍后重试"))
	}
	expiresAt := time.Now().UTC().Add(30 * time.Minute)
	if cfgRow.CloseAfterMinutes > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(cfgRow.CloseAfterMinutes) * time.Minute)
	}
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("订单缺少实收金额快照"))
	}
	checkout, err := payment.CheckoutPinned(
		context.Background(), provider, config, order.ProviderID, order.ProviderConfigID,
		order.MerchantOrderNo, order.ProductName, order.ChargeCurrency, order.PaymentMethod, config["returnUrl"],
		order.ChargeAmountFen, expiresAt,
	)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	order.Status = model.PaymentOrderStatusPending
	order.CheckoutMode = checkout.Mode
	order.CheckoutValue = checkout.Value
	if !checkout.ExpiresAt.IsZero() {
		order.CheckoutExpiresAt = checkout.ExpiresAt.UTC().Format(time.RFC3339)
	}
	order.UpdatedAt = now()
	_, _ = repository.SavePaymentOrder(order)
	return PaymentOrderCreateResult{OrderID: order.ID, QRCode: checkout.Value, CheckoutMode: checkout.Mode, ProviderID: order.ProviderID}, nil
}

func GetPaymentOrderForUser(userID, orderID string) (model.PaymentOrder, error) {
	order, ok, err := repository.GetPaymentOrderByID(orderID)
	if err != nil {
		return model.PaymentOrder{}, paymentUserError(err)
	}
	if !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("订单不存在"))
	}
	if order.UserID != userID {
		return model.PaymentOrder{}, paymentUserError(errors.New("无权访问该订单"))
	}
	order.NotifyRaw = ""
	order.CheckoutValue = ""
	return order, nil
}

func ListMyPaymentOrders(q model.Query, userID string) (model.PaymentOrderList, error) {
	items, total, err := repository.ListPaymentOrders(q, userID)
	if err != nil {
		return model.PaymentOrderList{}, err
	}
	for i := range items {
		items[i].NotifyRaw = ""
		items[i].CheckoutValue = ""
	}
	return model.PaymentOrderList{Items: items, Total: int(total)}, nil
}

func ListAdminPaymentOrders(q model.Query) (model.PaymentOrderList, error) {
	items, total, err := repository.ListPaymentOrders(q, "")
	if err != nil {
		return model.PaymentOrderList{}, err
	}
	for i := range items {
		items[i].NotifyRaw = ""
		items[i].CheckoutValue = ""
	}
	return model.PaymentOrderList{Items: items, Total: int(total)}, nil
}

func FulfillPaymentOrder(merchantOrderNo, tradeNo, notifyRaw, paidAt string) error {
	if paidAt == "" {
		paidAt = now()
	}
	return repository.FulfillPaymentOrder(merchantOrderNo, tradeNo, notifyRaw, paidAt)
}

func paymentNotifyPaidAt(paidAt time.Time) string {
	if paidAt.IsZero() {
		return now()
	}
	return paidAt.UTC().Format(time.RFC3339)
}

// AcceptPaymentNotification 验签后写入收件箱，并尝试立即履约；失败由 worker 重试。
func AcceptPaymentNotification(providerID, configID string, headers http.Header, rawBody []byte) error {
	providerID = strings.TrimSpace(providerID)
	configID = strings.TrimSpace(configID)
	registry, err := payment.DefaultRegistry()
	if err != nil {
		return err
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return errors.New("未知支付通知渠道")
	}
	cfgRow, err := repository.GetPaymentProviderConfig(configID)
	if err != nil {
		return err
	}
	if cfgRow == nil || cfgRow.ProviderID != providerID {
		return errors.New("支付通知配置版本不存在")
	}
	config, err := payment.ParseConfigCipher(cfgRow.ConfigCipher)
	if err != nil {
		return err
	}
	notice, err := provider.VerifyNotification(context.Background(), config, headers, rawBody)
	if err != nil {
		return err
	}
	if !notice.Paid {
		return nil
	}
	order, ok, err := repository.GetPaymentOrderByProviderMerchant(providerID, notice.MerchantOrderNo)
	if err != nil || !ok || order.ProviderConfigID != cfgRow.ID {
		return errors.New("支付通知订单不存在或配置版本不匹配")
	}
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return errors.New("订单缺少实收金额快照")
	}
	if notice.AmountFen != order.ChargeAmountFen || (notice.Currency != "" && notice.Currency != order.ChargeCurrency) {
		return errors.New("金额不一致")
	}
	normalized, err := json.Marshal(notice.Result)
	if err != nil {
		return err
	}
	payloadCipher, err := secret.Encrypt(string(rawBody))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(rawBody)
	eventID := strings.TrimSpace(notice.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(notice.ProviderTradeNo)
	}
	if eventID == "" {
		eventID = notice.MerchantOrderNo + ":paid"
	}
	if len(eventID) > 160 {
		eventID = eventID[:160]
	}
	timestamp := now()
	inbox := &model.PaymentNotification{
		ID: newID("pnt"), ProviderID: providerID, ProviderEventID: eventID,
		ProviderConfigID: cfgRow.ID, MerchantOrderNo: order.MerchantOrderNo, PaymentOrderID: order.ID,
		PayloadDigest: hex.EncodeToString(digest[:]), PayloadCipher: payloadCipher, NormalizedJSON: string(normalized),
		Status: model.PaymentNotificationPending, NextAttemptAt: timestamp, CreatedAt: timestamp, UpdatedAt: timestamp,
	}
	created, err := repository.SaveVerifiedPaymentNotification(inbox)
	if err != nil {
		return err
	}
	if !created {
		return nil
	}
	if err := processPaymentNotification(inbox); err != nil {
		_ = repository.RetryPaymentNotification(inbox.ID, err.Error(), time.Now().Add(5*time.Second))
	}
	return nil
}

func processPaymentNotification(notification *model.PaymentNotification) error {
	if notification == nil {
		return errors.New("支付通知无效")
	}
	var result payment.Result
	if err := json.Unmarshal([]byte(notification.NormalizedJSON), &result); err != nil {
		return err
	}
	if !result.Paid {
		return errors.New("支付通知不是成功状态")
	}
	if err := FulfillPaymentOrder(result.MerchantOrderNo, result.ProviderTradeNo, "notification:"+notification.ID, paymentNotifyPaidAt(result.PaidAt)); err != nil {
		return err
	}
	return repository.CompletePaymentNotification(notification.ID)
}

// UserCreditsSummaryView 用户算力摘要。
type UserCreditsSummaryView struct {
	Credits                  float64 `json:"credits"`
	ExpiringWithin7Days      int64   `json:"expiringWithin7Days"`
	SignupBonusMicrocredits  int64   `json:"signupBonusMicrocredits"`
	CheckinBonusMicrocredits int64   `json:"checkinBonusMicrocredits"`
	CheckedInToday           bool    `json:"checkedInToday"`
}

func UserCreditsSummary(userID string) (UserCreditsSummaryView, error) {
	_, ok, err := repository.GetUserByID(userID)
	if err != nil || !ok {
		return UserCreditsSummaryView{}, errors.New("用户不存在")
	}
	account, _ := repository.GetOrCreateCreditAccount(userID)
	rewards, _ := PublicCreditRewards(userID)
	return UserCreditsSummaryView{
		Credits:                  repository.AccountAvailableCredits(account),
		ExpiringWithin7Days:      0,
		SignupBonusMicrocredits:  rewards.SignupBonusMicrocredits,
		CheckinBonusMicrocredits: rewards.CheckinBonusMicrocredits,
		CheckedInToday:           rewards.CheckedInToday,
	}, nil
}

// EnabledPaymentProvider 用户端可选支付渠道。
type EnabledPaymentProvider struct {
	ProviderID         string                  `json:"providerId"`
	PluginID           string                  `json:"pluginId"`
	Version            string                  `json:"version,omitempty"`
	Name               string                  `json:"name"`
	Icon               string                  `json:"icon,omitempty"`
	CheckoutMode       string                  `json:"checkoutMode,omitempty"`
	Enabled            bool                    `json:"enabled"`
	ConfigID           string                  `json:"configId"`
	CloseAfterMinutes  int                     `json:"closeAfterMinutes"`
	SettlementCurrency string                  `json:"settlementCurrency"`
	Methods            []payment.PaymentMethod `json:"methods"`
}

func ListEnabledPaymentProviders() ([]EnabledPaymentProvider, error) {
	registry, err := payment.DefaultRegistry()
	if err != nil {
		return nil, err
	}
	out := make([]EnabledPaymentProvider, 0)
	for _, desc := range registry.Descriptors() {
		cfg, err := repository.LatestPaymentProviderConfig(desc.ID)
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
		out = append(out, EnabledPaymentProvider{
			ProviderID: desc.ID, PluginID: desc.PluginID, Version: desc.PluginVersion,
			Name: desc.Name, Icon: desc.Icon, CheckoutMode: desc.CheckoutMode,
			Enabled: true, ConfigID: cfg.ID, CloseAfterMinutes: cfg.CloseAfterMinutes,
			SettlementCurrency: payment.SettlementCurrency(values), Methods: methods,
		})
	}
	return out, nil
}

func AdminSyncPaymentOrder(orderID string) (model.PaymentOrder, error) {
	order, ok, err := repository.GetPaymentOrderByID(strings.TrimSpace(orderID))
	if err != nil {
		return model.PaymentOrder{}, err
	}
	if !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("订单不存在"))
	}
	if order.Status == model.PaymentOrderStatusCredited || order.Status == model.PaymentOrderStatusClosed {
		order.NotifyRaw = ""
		order.CheckoutValue = ""
		return order, nil
	}
	provider, config, _, err := paymentRuntimeForOrder(order)
	if err != nil {
		return model.PaymentOrder{}, paymentUserError(err)
	}
	result, err := provider.QueryOrder(context.Background(), config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if err != nil {
		return model.PaymentOrder{}, paymentUserError(err)
	}
	if result.Paid {
		if err := FulfillPaymentOrder(order.MerchantOrderNo, result.ProviderTradeNo, "reconcile:"+order.ProviderID, paymentNotifyPaidAt(result.PaidAt)); err != nil {
			return model.PaymentOrder{}, paymentUserError(err)
		}
	} else if result.Closed {
		if err := markPaymentOrderClosed(order.ID); err != nil {
			return model.PaymentOrder{}, paymentUserError(err)
		}
	}
	updated, ok, err := repository.GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("同步后读取订单失败"))
	}
	updated.NotifyRaw = ""
	updated.CheckoutValue = ""
	return updated, nil
}

func AdminClosePaymentOrder(orderID string) (model.PaymentOrder, error) {
	order, ok, err := repository.GetPaymentOrderByID(strings.TrimSpace(orderID))
	if err != nil {
		return model.PaymentOrder{}, err
	}
	if !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("订单不存在"))
	}
	if order.Status == model.PaymentOrderStatusCredited {
		return model.PaymentOrder{}, paymentUserError(errors.New("已支付订单不可关闭"))
	}
	if order.Status == model.PaymentOrderStatusClosed {
		order.NotifyRaw = ""
		order.CheckoutValue = ""
		return order, nil
	}
	if err := closePaymentOrder(context.Background(), &order); err != nil {
		return model.PaymentOrder{}, paymentUserError(err)
	}
	updated, ok, err := repository.GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("关单后读取订单失败"))
	}
	updated.NotifyRaw = ""
	updated.CheckoutValue = ""
	return updated, nil
}

func closePaymentOrder(ctx context.Context, order *model.PaymentOrder) error {
	if order == nil {
		return errors.New("订单不存在")
	}
	provider, config, _, err := paymentRuntimeForOrder(*order)
	if err != nil {
		return err
	}
	queryNotFound := false
	result, queryErr := provider.QueryOrder(ctx, config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if queryErr == nil {
		if strings.TrimSpace(result.MerchantOrderNo) != "" && result.MerchantOrderNo != order.MerchantOrderNo {
			return errors.New("支付凭证与订单不一致")
		}
		if result.Paid {
			return FulfillPaymentOrder(order.MerchantOrderNo, result.ProviderTradeNo, "close-query", paymentNotifyPaidAt(result.PaidAt))
		}
		if result.Closed {
			return repository.MarkPaymentOrderClosedWithStatus(order.ID, result.ProviderStatus)
		}
	} else if errors.Is(queryErr, payment.ErrOrderNotFound) {
		queryNotFound = true
	} else {
		return errors.New("关单前查单失败，请稍后重试")
	}
	closed, err := provider.CloseOrder(ctx, config, payment.CloseRequest{MerchantOrderNo: order.MerchantOrderNo})
	if err == nil {
		if closed.MerchantOrderNo == "" {
			closed.MerchantOrderNo = order.MerchantOrderNo
		}
		if strings.TrimSpace(closed.MerchantOrderNo) != order.MerchantOrderNo {
			return errors.New("支付凭证与订单不一致")
		}
		if closed.Paid {
			return FulfillPaymentOrder(order.MerchantOrderNo, closed.ProviderTradeNo, "close-result", paymentNotifyPaidAt(closed.PaidAt))
		}
		return repository.MarkPaymentOrderClosedWithStatus(order.ID, firstNonEmpty(closed.ProviderStatus, "CLOSED"))
	}
	recheck, recheckErr := provider.QueryOrder(ctx, config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if recheckErr == nil {
		if strings.TrimSpace(recheck.MerchantOrderNo) != "" && recheck.MerchantOrderNo != order.MerchantOrderNo {
			return errors.New("支付凭证与订单不一致")
		}
		if recheck.Paid {
			return FulfillPaymentOrder(order.MerchantOrderNo, recheck.ProviderTradeNo, "close-recheck", paymentNotifyPaidAt(recheck.PaidAt))
		}
		if recheck.Closed {
			return repository.MarkPaymentOrderClosedWithStatus(order.ID, recheck.ProviderStatus)
		}
	}
	if queryNotFound && errors.Is(err, payment.ErrOrderNotFound) && errors.Is(recheckErr, payment.ErrOrderNotFound) {
		return repository.MarkPaymentOrderClosedWithStatus(order.ID, "NOT_FOUND")
	}
	return errors.New("支付渠道关单失败，请稍后重试")
}

func markPaymentOrderClosed(orderID string) error {
	return repository.MarkPaymentOrderClosedWithStatus(orderID, "CLOSED")
}

func reconcileExpiredPaymentOrders(ctx context.Context) {
	orders, err := repository.ClaimExpiredPaymentOrders(32)
	if err != nil {
		return
	}
	for i := range orders {
		order := &orders[i]
		opCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := closePaymentOrder(opCtx, order)
		cancel()
		if err != nil {
			_ = repository.RestoreClosingPaymentOrder(order.ID, err.Error())
		}
	}
}

// PaymentReconcileRunView 对账批次视图。
type PaymentReconcileRunView struct {
	ID             string `json:"id"`
	ProviderID     string `json:"providerId"`
	ConfigID       string `json:"configId"`
	BillDate       string `json:"billDate"`
	Kind           string `json:"kind"`
	Status         string `json:"status"`
	MatchItems     int    `json:"matchItems"`
	RecoveredItems int    `json:"recoveredItems"`
	ErrorItems     int    `json:"errorItems"`
	Scanned        int    `json:"scanned"`
	Error          string `json:"error"`
	StartedAt      string `json:"startedAt"`
	CompletedAt    string `json:"completedAt"`
	CreatedAt      string `json:"createdAt"`
}

// PaymentReconcileItemView 对账明细视图。
type PaymentReconcileItemView struct {
	ID              string `json:"id"`
	RunID           string `json:"runId"`
	ProviderID      string `json:"providerId"`
	PaymentOrderID  string `json:"paymentOrderId"`
	MerchantOrderNo string `json:"merchantOrderNo"`
	Result          string `json:"result"`
	Detail          string `json:"detail"`
	CreatedAt       string `json:"createdAt"`
	ProviderTradeNo string `json:"providerTradeNo"`
	AmountFen       int64  `json:"amountFen"`
	Currency        string `json:"currency"`
}

// PaymentSyncPendingFailure 单笔同步失败项。
type PaymentSyncPendingFailure struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// PaymentSyncPendingResult 待支付订单批量同步结果。
type PaymentSyncPendingResult struct {
	Scanned     int                         `json:"scanned"`
	Synced      int                         `json:"synced"`
	Paid        int                         `json:"paid"`
	Closed      int                         `json:"closed"`
	Failed      []PaymentSyncPendingFailure `json:"failed"`
	FailedCount int                         `json:"failedCount"`
}

func marshalPaymentReconciliationRun(row model.PaymentReconciliationRun) PaymentReconcileRunView {
	return PaymentReconcileRunView{
		ID: row.ID, ProviderID: row.ProviderID, ConfigID: row.ConfigID, BillDate: row.BillDate,
		Kind: row.Kind, Status: row.Status,
		MatchItems: row.MatchItems, RecoveredItems: row.RecoveredItems, ErrorItems: row.Failed,
		Scanned: row.Scanned, Error: strings.TrimSpace(row.Error),
		StartedAt: row.StartedAt, CompletedAt: row.CompletedAt, CreatedAt: row.CreatedAt,
	}
}

func AdminListPaymentReconciliationRuns(q model.Query) ([]PaymentReconcileRunView, int64, error) {
	q.Method = "trade_bill"
	rows, total, err := repository.ListPaymentReconciliationRunsFiltered(q)
	if err != nil {
		return nil, 0, err
	}
	out := make([]PaymentReconcileRunView, 0, len(rows))
	for _, row := range rows {
		out = append(out, marshalPaymentReconciliationRun(row))
	}
	return out, total, nil
}

func AdminPaymentReconciliationDetail(runID, result string) (PaymentReconcileRunView, []PaymentReconcileItemView, error) {
	runID = strings.TrimSpace(runID)
	run, err := repository.GetPaymentReconciliationRun(runID)
	if err != nil {
		return PaymentReconcileRunView{}, nil, err
	}
	if run == nil {
		return PaymentReconcileRunView{}, nil, paymentUserError(errors.New("对账记录不存在"))
	}
	if strings.TrimSpace(run.Kind) != "trade_bill" {
		return PaymentReconcileRunView{}, nil, paymentUserError(errors.New("对账记录不存在"))
	}
	items, err := repository.ListPaymentReconciliationItemsFiltered(runID, result)
	if err != nil {
		return PaymentReconcileRunView{}, nil, err
	}
	orderIDs := make([]string, 0, len(items))
	for _, item := range items {
		if id := strings.TrimSpace(item.PaymentOrderID); id != "" {
			orderIDs = append(orderIDs, id)
		}
	}
	orders, _ := repository.MapPaymentOrdersByIDs(orderIDs)
	views := make([]PaymentReconcileItemView, 0, len(items))
	for _, item := range items {
		view := PaymentReconcileItemView{
			ID: item.ID, RunID: item.RunID, ProviderID: item.ProviderID,
			PaymentOrderID: item.PaymentOrderID, MerchantOrderNo: item.MerchantOrderNo,
			Result: item.Result, Detail: item.Detail, CreatedAt: item.CreatedAt,
		}
		if order, ok := orders[item.PaymentOrderID]; ok {
			view.ProviderTradeNo = order.ProviderTradeNo
			view.AmountFen = order.ChargeAmountFen
			view.Currency = order.ChargeCurrency
			if view.AmountFen == 0 {
				view.AmountFen = order.AmountFen
				view.Currency = order.Currency
			}
		}
		views = append(views, view)
	}
	return marshalPaymentReconciliationRun(*run), views, nil
}

func AdminSyncPendingPaymentOrders(limit int) (PaymentSyncPendingResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	orders, err := repository.ListPendingPaymentOrders(limit)
	if err != nil {
		return PaymentSyncPendingResult{}, err
	}
	result := PaymentSyncPendingResult{Failed: []PaymentSyncPendingFailure{}}
	for _, order := range orders {
		before := order.Status
		next, syncErr := AdminSyncPaymentOrder(order.ID)
		if syncErr != nil {
			result.Failed = append(result.Failed, PaymentSyncPendingFailure{ID: order.ID, Message: syncErr.Error()})
			continue
		}
		result.Synced++
		switch {
		case next.Status == model.PaymentOrderStatusCredited && before != model.PaymentOrderStatusCredited:
			result.Paid++
		case next.Status == model.PaymentOrderStatusClosed && before != model.PaymentOrderStatusClosed:
			result.Closed++
		}
	}
	result.Scanned = len(orders)
	result.FailedCount = len(result.Failed)
	return result, nil
}
