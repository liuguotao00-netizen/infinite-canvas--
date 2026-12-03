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

func expireAtFromPaid(paidAt string, validDays int) string {
	if validDays <= 0 {
		return ""
	}
	t, err := time.Parse(time.RFC3339, paidAt)
	if err != nil {
		t = time.Now().UTC()
	}
	return t.AddDate(0, 0, validDays).Format(time.RFC3339)
}

func CreatePaymentOrder(userID, packageID string) (PaymentOrderCreateResult, error) {
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("请选择充值套餐"))
	}
	pkg, err := GetCreditPackage(packageID)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if !pkg.Enabled {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("套餐已下架"))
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
	if pkg.PayPriceCents <= 0 {
		return PaymentOrderCreateResult{}, paymentUserError(errors.New("套餐实付价格无效"))
	}

	timestamp := now()
	order, found, err := repository.FindPendingPaymentOrder(userID, packageID)
	if err != nil {
		return PaymentOrderCreateResult{}, paymentUserError(err)
	}
	if !found {
		order = model.PaymentOrder{
			ID:                 newID("ord"),
			UserID:             userID,
			PackageID:          pkg.ID,
			PackageName:        pkg.Name,
			Credits:            pkg.Credits,
			BonusCredits:       pkg.BonusCredits,
			OriginalPriceCents: pkg.OriginalPriceCents,
			PayPriceCents:      pkg.PayPriceCents,
			ValidDays:          pkg.ValidDays,
			Status:             model.PaymentOrderStatusPending,
			Channel:            "alipay",
			OutTradeNo:         newID("pay"),
			CreatedAt:          timestamp,
			UpdatedAt:          timestamp,
		}
		if _, err := repository.SavePaymentOrder(order); err != nil {
			return PaymentOrderCreateResult{}, paymentUserError(err)
		}
	}

	qr, err := payment.PrecreateQR(context.Background(), alipayCfg, order.OutTradeNo, order.PackageName, order.PayPriceCents)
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
	qr, err := payment.PrecreateQR(context.Background(), alipayCfg, order.OutTradeNo, order.PackageName, order.PayPriceCents)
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
	expireAt := expireAtFromPaid(paidAt, order.ValidDays)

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

		balance := 0.0
		if order.Credits > 0 {
			var err error
			balance, err = repository.GrantCreditLot(tx, model.CreditLot{
				UserID:    order.UserID,
				Source:    model.CreditLotSourceRechargePackage,
				SourceID:  order.ID,
				Amount:    order.Credits,
				Remaining: order.Credits,
				ExpireAt:  expireAt,
				CreatedAt: paidAt,
			}, paidAt)
			if err != nil {
				return err
			}
			if err := tx.Create(&model.CreditLog{
				ID:        newID("credit"),
				UserID:    order.UserID,
				Type:      model.CreditLogTypeRechargePackage,
				Amount:    order.Credits,
				Balance:   balance,
				RelatedID: order.ID,
				Remark:    order.PackageName,
				CreatedAt: paidAt,
			}).Error; err != nil {
				return err
			}
		}
		if order.BonusCredits > 0 {
			var err error
			balance, err = repository.GrantCreditLot(tx, model.CreditLot{
				UserID:    order.UserID,
				Source:    model.CreditLotSourceRechargeBonus,
				SourceID:  order.ID,
				Amount:    order.BonusCredits,
				Remaining: order.BonusCredits,
				ExpireAt:  expireAt,
				CreatedAt: paidAt,
			}, paidAt)
			if err != nil {
				return err
			}
			if err := tx.Create(&model.CreditLog{
				ID:        newID("credit"),
				UserID:    order.UserID,
				Type:      model.CreditLogTypeRechargeBonus,
				Amount:    order.BonusCredits,
				Balance:   balance,
				RelatedID: order.ID,
				Remark:    order.PackageName,
				CreatedAt: paidAt,
			}).Error; err != nil {
				return err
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
	expected := fmt.Sprintf("%.2f", float64(0)/100) // placeholder
	order, ok, err := repository.GetPaymentOrderByOutTradeNo(notification.OutTradeNo)
	if err == nil && ok {
		expected = fmt.Sprintf("%.2f", float64(order.PayPriceCents)/100)
	}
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