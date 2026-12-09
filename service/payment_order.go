package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"mfncanvas/model"
	"mfncanvas/repository"
	"mfncanvas/service/payment"
	"github.com/smartwalle/alipay/v3"
	"gorm.io/gorm"
)

type PaymentOrderCreateResult struct {
	OrderID string `json:"orderId"`
	QRCode  string `json:"qrCode"`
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

func paymentSettings() (model.AlipayPaymentSetting, string, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.AlipayPaymentSetting{}, "", err
	}
	private := normalizePrivateSetting(settings.Private)
	origin := strings.TrimRight(strings.TrimSpace(private.Payment.SiteOrigin), "/")
	return private.Payment.Alipay, origin, nil
}

func CreatePaymentOrder(userID, productID string) (PaymentOrderCreateResult, error) {
	productID = strings.TrimSpace(productID)
	if productID == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("请选择充值商品"))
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
		if result, handled, err := createMembershipCreditsOrder(userID, strings.TrimPrefix(productID, "membership-")); handled {
			return result, err
		}
	}
	if !product.CanPurchase {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("商品当前不可购买"))
	}
	alipayCfg, origin, err := paymentSettings()
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if !alipayCfg.Enabled {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("支付未配置或未启用，请在后台开启支付宝并保存"))
	}
	if origin == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("请先在后台配置站点对外 URL"))
	}

	timestamp := now()
	order, found, err := repository.FindPendingPaymentOrder(userID, productID)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if !found {
		payFen := product.PayPriceCents()
		if payFen <= 0 {
			return PaymentOrderCreateResult{}, paymentUserError(errors.New("商品价格无效"))
		}
		settings, err := repository.GetSettings()
		if err != nil {
			return PaymentOrderCreateResult{}, paymentUserError(err)
		}
		paymentSetting := normalizePrivatePaymentSetting(settings.Private.Payment)
		order = model.PaymentOrder{
			ID: newID("ord"), UserID: userID, ProductID: product.ID, ProductName: product.Name,
			ProductKind: string(product.Kind), Credits: model.MicroToCredits(product.CreditsMicrocredits),
			CreditsMicrocredits: product.CreditsMicrocredits,
			StorageBytes: product.StorageBytes, StorageDurationDays: product.StorageDurationDays,
			MembershipDays: product.MembershipDays, MembershipGroup: product.MembershipGroup,
			PayPriceCents: payFen, Currency: product.Currency,
			Status: model.PaymentOrderStatusPending, Channel: "alipay", OutTradeNo: newID("pay"),
			CreatedAt: timestamp, UpdatedAt: timestamp,
		}
		if product.Kind == model.TopupProductKindMembership {
			order.CreditsMicrocredits = product.CreditsMicrocredits
			order.Credits = model.MicroToCredits(product.CreditsMicrocredits)
		}
		if err := repository.CreatePaymentOrderWithProduct(&order, paymentSetting); err != nil {
			return PaymentOrderCreateResult{}, paymentUserError(err)
		}
	}

	qr, err := payment.PrecreateQR(context.Background(), alipayCfg, order.OutTradeNo, order.ProductName, order.PayPriceCents)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	return PaymentOrderCreateResult{OrderID: order.ID, QRCode: qr}, nil
}

func RefreshPaymentOrderPay(userID, orderID string) (PaymentOrderCreateResult, error) {
	order, ok, err := repository.GetPaymentOrderByID(orderID)
	if err != nil || !ok {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("订单不存在"))
	}
	if order.UserID != userID {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("无权访问该订单"))
	}
	if order.Status != model.PaymentOrderStatusPending {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("订单状态不可支付"))
	}
	alipayCfg, _, err := paymentSettings()
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	qr, err := payment.PrecreateQR(context.Background(), alipayCfg, order.OutTradeNo, order.ProductName, order.PayPriceCents)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	return PaymentOrderCreateResult{OrderID: order.ID, QRCode: qr}, nil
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
	return order, nil
}

func ListMyPaymentOrders(q model.Query, userID string) (model.PaymentOrderList, error) {
	items, total, err := repository.ListPaymentOrders(q, userID)
	if err != nil {
		return model.PaymentOrderList{}, err
	}
	for i := range items {
		items[i].NotifyRaw = ""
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
	}
	return model.PaymentOrderList{Items: items, Total: int(total)}, nil
}

func FulfillPaymentOrder(outTradeNo, tradeNo, notifyRaw, paidAt string) error {
	order, ok, err := repository.GetPaymentOrderByOutTradeNo(outTradeNo)
	if err != nil || !ok {
		return errors.New("订单不存在")
	}
	if order.Status == model.PaymentOrderStatusPaid {
		return nil
	}
	if paidAt == "" {
		paidAt = now()
	}
	db, err := repository.DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.PaymentOrder{}).
			Where("id = ? AND status = ?", order.ID, model.PaymentOrderStatusPending).
			Updates(map[string]any{
				"status":     model.PaymentOrderStatusPaid,
				"trade_no":   tradeNo,
				"notify_raw": notifyRaw,
				"paid_at":    paidAt,
				"updated_at": paidAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}

		if _, err := repository.ExpireUserLotsLazy(tx, order.UserID, paidAt); err != nil {
			return err
		}

		kind := order.ProductKind
		if kind == "" {
			kind = model.ProductKindCredits
		}
		switch kind {
		case model.ProductKindStorage:
			if err := GrantStorageFromPayment(order.UserID, order.StorageBytes, order.StorageDurationDays, order.ID, order.ProductID, order.ProductName); err != nil {
				return err
			}
		case model.ProductKindMembership:
			credits := order.CreditsMicrocredits
			if credits <= 0 {
				credits = model.CreditsToMicro(order.Credits)
			}
			if err := GrantMembershipFromPayment(order.UserID, order.MembershipGroup, order.MembershipDays, order.ID, credits); err != nil {
				return err
			}
		default:
			totalMicro := order.CreditsMicrocredits
			if totalMicro <= 0 {
				totalMicro = model.CreditsToMicro(order.Credits)
			}
			if totalMicro > 0 {
				account, err := repository.AddPoolAvailable(order.UserID, model.CreditPoolGeneral, totalMicro, model.CreditLot{
					UserID: order.UserID, Source: model.CreditLotSourceRechargePackage, SourceID: order.ID,
					Pool: string(model.CreditPoolGeneral), AmountMicrocredits: totalMicro, RemainingMicrocredits: totalMicro,
					Amount: model.MicroToCredits(totalMicro), Remaining: model.MicroToCredits(totalMicro),
					ExpireAt: "", CreatedAt: paidAt,
				})
				if err != nil {
					return err
				}
				_ = repository.SyncUserCreditsDisplayFromAccount(order.UserID, account)
				total := account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits
				if err := tx.Create(&model.CreditLog{
					ID: newID("credit"), UserID: order.UserID, Type: model.CreditLogTypeRechargePackage,
					Amount: model.MicroToCredits(totalMicro), AmountMicrocredits: totalMicro,
					Balance: model.MicroToCredits(total), BalanceMicrocredits: total,
					Pool: string(model.CreditPoolGeneral), RelatedID: order.ID, Remark: order.ProductName, CreatedAt: paidAt,
				}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func HandleAlipayNotify(form url.Values) (string, error) {
	alipayCfg, _, err := paymentSettings()
	if err != nil {
		return "fail", err
	}
	client, err := payment.NewAlipayClient(alipayCfg)
	if err != nil {
		return "fail", err
	}
	notification, err := client.DecodeNotification(form)
	if err != nil {
		return "fail", err
	}
	if notification.TradeStatus != alipay.TradeStatusSuccess && notification.TradeStatus != alipay.TradeStatusFinished {
		return "success", nil
	}
	order, ok, err := repository.GetPaymentOrderByOutTradeNo(notification.OutTradeNo)
	if err != nil || !ok {
		return "fail", errors.New("订单不存在")
	}
	expected := fmt.Sprintf("%.2f", float64(order.PayPriceCents)/100)
	if strings.TrimSpace(notification.TotalAmount) != expected {
		return "fail", errors.New("金额不一致")
	}
	raw := form.Encode()
	paidAt := notification.GmtPayment
	if paidAt == "" {
		paidAt = now()
	}
	if err := FulfillPaymentOrder(notification.OutTradeNo, notification.TradeNo, raw, paidAt); err != nil {
		return "fail", err
	}
	return "success", nil
}

func resolveMembershipPayFen(userID string, card *model.MembershipCard) (int, string, error) {
	if card == nil {
		return 0, "", errors.New("会员卡不可用")
	}
	currency := strings.ToUpper(strings.TrimSpace(card.Currency))
	if currency == "" {
		currency = "CNY"
	}
	switch currency {
	case "CREDITS":
		return card.AmountFen, "credits", nil
	case "USD":
		if card.AmountFen <= 0 {
			return 0, currency, errors.New("会员卡价格无效")
		}
		user, ok, err := repository.GetUserByID(userID)
		if err != nil || !ok {
			return card.AmountFen, currency, nil
		}
		code, _ := EffectiveUserGroupCode(user, time.Now().UTC())
		group, err := repository.GetUserGroupByCode(code)
		if err != nil || group == nil || group.PointsPerUSDMicrocredits <= 0 || group.PointsPerCNYMicrocredits <= 0 {
			return card.AmountFen, currency, nil
		}
		// AmountFen 存美元分；按组点价换算为等值人民币分以便支付宝收款。
		usd := float64(card.AmountFen) / 100.0
		credits := usd * float64(group.PointsPerUSDMicrocredits) / float64(model.CreditScale)
		cny := credits * float64(model.CreditScale) / float64(group.PointsPerCNYMicrocredits)
		fen := int(cny*100 + 0.5)
		if fen <= 0 {
			fen = card.AmountFen
		}
		return fen, currency, nil
	default:
		return card.AmountFen, "CNY", nil
	}
}

// createMembershipCreditsOrder 币种为 credits 时用通用池扣费即时开通，不走支付宝。
func createMembershipCreditsOrder(userID, term string) (PaymentOrderCreateResult, bool, error) {
	card, err := GetMembershipCard(term)
	if err != nil || card == nil {
		return PaymentOrderCreateResult{}, false, paymentUserError(errors.New("会员卡不可用"))
	}
	if !strings.EqualFold(strings.TrimSpace(card.Currency), "credits") {
		return PaymentOrderCreateResult{}, false, nil
	}
	if card.AmountFen <= 0 {
		return PaymentOrderCreateResult{}, true, paymentUserError(errors.New("会员卡价格无效"))
	}
	priceCredits := float64(card.AmountFen) / 100.0
	timestamp := now()
	order := model.PaymentOrder{
		ID: newID("ord"), UserID: userID, ProductID: model.MembershipProductID(card.Term), ProductName: card.Name,
		ProductKind: model.ProductKindMembership, MembershipDays: card.DurationDays,
		MembershipGroup: card.MembershipGroup, CreditsMicrocredits: card.CreditsMicrocredits,
		Credits: model.MicroToCredits(card.CreditsMicrocredits),
		PayPriceCents: card.AmountFen, Currency: "credits",
		Status: model.PaymentOrderStatusPending, Channel: "credits", OutTradeNo: newID("pay"),
		CreatedAt: timestamp, UpdatedAt: timestamp,
	}
	if _, err := repository.SavePaymentOrder(order); err != nil {
		return PaymentOrderCreateResult{}, true, paymentUserError(err)
	}
	if err := ConsumeUserCreditsFromPool(userID, model.CreditPoolGeneral, "membership:"+card.Term, priceCredits); err != nil {
		order.Status = model.PaymentOrderStatusFailed
		order.UpdatedAt = timestamp
		_, _ = repository.SavePaymentOrder(order)
		return PaymentOrderCreateResult{}, true, err
	}
	if err := FulfillPaymentOrder(order.OutTradeNo, "credits:"+order.ID, "credits", timestamp); err != nil {
		_ = RefundUserCredits(userID, "membership:"+card.Term, priceCredits, "/membership")
		return PaymentOrderCreateResult{}, true, paymentUserError(err)
	}
	return PaymentOrderCreateResult{OrderID: order.ID, QRCode: ""}, true, nil
}

type CreditsSummary struct {
	Credits              float64 `json:"credits"`
	ExpiringWithin7Days  float64 `json:"expiringWithin7Days"`
}

func UserCreditsSummary(userID string) (CreditsSummary, error) {
	user, ok, err := repository.GetUserByID(userID)
	if err != nil || !ok {
		return CreditsSummary{}, errors.New("用户不存在")
	}
	expiring, err := repository.SumUserExpiringWithin(userID, now(), 7*24*time.Hour)
	if err != nil {
		return CreditsSummary{}, err
	}
	return CreditsSummary{Credits: user.Credits, ExpiringWithin7Days: expiring}, nil
}

func ListMyCreditLogs(q model.Query, userID string) (model.CreditLogList, error) {
	q.UserID = userID
	logs, total, err := repository.ListCreditLogs(q)
	if err != nil {
		return model.CreditLogList{}, err
	}
	return model.CreditLogList{Items: logs, Total: int(total)}, nil
}

// AdminSyncPaymentOrder 向渠道查单；已支付则履约，已关闭则落本地 closed。
func AdminSyncPaymentOrder(orderID string) (model.PaymentOrder, error) {
	order, ok, err := repository.GetPaymentOrderByID(strings.TrimSpace(orderID))
	if err != nil {
		return model.PaymentOrder{}, err
	}
	if !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("订单不存在"))
	}
	if order.Status == model.PaymentOrderStatusPaid || order.Status == model.PaymentOrderStatusClosed {
		order.NotifyRaw = ""
		return order, nil
	}
	alipayCfg, _, err := paymentSettings()
	if err != nil {
		return model.PaymentOrder{}, err
	}
	rsp, err := payment.QueryTrade(context.Background(), alipayCfg, order.OutTradeNo)
	if err != nil {
		return model.PaymentOrder{}, paymentUserError(err)
	}
	switch rsp.TradeStatus {
	case alipay.TradeStatusSuccess, alipay.TradeStatusFinished:
		paidAt := now()
		if err := FulfillPaymentOrder(order.OutTradeNo, rsp.TradeNo, "", paidAt); err != nil {
			return model.PaymentOrder{}, paymentUserError(err)
		}
	case alipay.TradeStatusClosed:
		if err := markPaymentOrderClosed(order.ID); err != nil {
			return model.PaymentOrder{}, paymentUserError(err)
		}
	}
	updated, ok, err := repository.GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("同步后读取订单失败"))
	}
	updated.NotifyRaw = ""
	return updated, nil
}

// AdminClosePaymentOrder 关闭未支付订单（先渠道关单再本地落库）。
func AdminClosePaymentOrder(orderID string) (model.PaymentOrder, error) {
	order, ok, err := repository.GetPaymentOrderByID(strings.TrimSpace(orderID))
	if err != nil {
		return model.PaymentOrder{}, err
	}
	if !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("订单不存在"))
	}
	if order.Status == model.PaymentOrderStatusPaid {
		return model.PaymentOrder{}, paymentUserError(errors.New("已支付订单不可关闭"))
	}
	if order.Status == model.PaymentOrderStatusClosed {
		order.NotifyRaw = ""
		return order, nil
	}
	alipayCfg, _, err := paymentSettings()
	if err != nil {
		return model.PaymentOrder{}, err
	}
	if err := payment.CloseTrade(context.Background(), alipayCfg, order.OutTradeNo); err != nil {
		return model.PaymentOrder{}, paymentUserError(err)
	}
	if err := markPaymentOrderClosed(order.ID); err != nil {
		return model.PaymentOrder{}, paymentUserError(err)
	}
	updated, ok, err := repository.GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		return model.PaymentOrder{}, paymentUserError(errors.New("关单后读取订单失败"))
	}
	updated.NotifyRaw = ""
	return updated, nil
}

func markPaymentOrderClosed(orderID string) error {
	order, ok, err := repository.GetPaymentOrderByID(orderID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("订单不存在")
	}
	db, err := repository.DB()
	if err != nil {
		return err
	}
	nowAt := now()
	res := db.Model(&model.PaymentOrder{}).
		Where("id = ? AND status = ?", orderID, model.PaymentOrderStatusPending).
		Updates(map[string]any{
			"status":     model.PaymentOrderStatusClosed,
			"updated_at": nowAt,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 1 && order.StockReserved {
		_ = repository.RestoreTopupStock(order.ProductID)
	}
	return nil
}