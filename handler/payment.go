package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/service"
)

type createPaymentOrderRequest struct {
	ProductID string `json:"productId"`
}

func PaymentOrdersHint(w http.ResponseWriter, r *http.Request) {
	Fail(w, "创建订单请使用 POST /api/payment/orders 并传入 productId；我的订单列表请访问 GET /api/me/payment-orders")
}

func CreatePaymentOrder(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	var request createPaymentOrderRequest
	_ = json.NewDecoder(r.Body).Decode(&request)
	request.ProductID = strings.TrimSpace(request.ProductID)
	if request.ProductID == "" {
		Fail(w, "请选择充值商品（POST JSON：{\"productId\":\"商品 ID\"}）")
		return
	}
	result, err := service.CreatePaymentOrder(user.ID, request.ProductID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func RefreshPaymentOrderPay(w http.ResponseWriter, r *http.Request, orderID string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	result, err := service.RefreshPaymentOrderPay(user.ID, orderID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func GetPaymentOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	order, err := service.GetPaymentOrderForUser(user.ID, orderID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, order)
}

func AlipayNotify(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		w.Write([]byte("fail"))
		return
	}
	result, err := service.HandleAlipayNotify(r.Form)
	if err != nil {
		w.Write([]byte("fail"))
		return
	}
	w.Write([]byte(result))
}

func UserCreditsSummary(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	summary, err := service.UserCreditsSummary(user.ID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, summary)
}

func UserCreditLogs(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	result, err := service.ListMyCreditLogs(parseQuery(r), user.ID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func UserPaymentOrders(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	result, err := service.ListMyPaymentOrders(parseQuery(r), user.ID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminPaymentOrders(w http.ResponseWriter, r *http.Request) {
	result, err := service.ListAdminPaymentOrders(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSyncPaymentOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	order, err := service.AdminSyncPaymentOrder(orderID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, order)
}

func AdminClosePaymentOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	order, err := service.AdminClosePaymentOrder(orderID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, order)
}