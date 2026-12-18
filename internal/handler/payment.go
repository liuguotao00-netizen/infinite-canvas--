package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"mfncanvas/internal/service"
)

type createPaymentOrderRequest struct {
	ProductID      string `json:"productId"`
	ProviderID     string `json:"providerId"`
	Method         string `json:"method"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func CreatePaymentOrder(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	var request createPaymentOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	request.ProductID = strings.TrimSpace(request.ProductID)
	request.ProviderID = strings.TrimSpace(request.ProviderID)
	request.IdempotencyKey = strings.TrimSpace(request.IdempotencyKey)
	if request.ProductID == "" {
		Fail(w, "请选择充值商品（POST JSON：{\"productId\",\"providerId\",\"idempotencyKey\"}）")
		return
	}
	result, err := service.CreatePaymentOrder(user.ID, service.CreatePaymentOrderRequest{
		ProductID: request.ProductID, ProviderID: request.ProviderID, Method: strings.TrimSpace(request.Method),
		IdempotencyKey: request.IdempotencyKey,
	})
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func ListPaymentProviders(w http.ResponseWriter, r *http.Request) {
	result, err := service.ListEnabledPaymentProviders()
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

func PaymentNotify(w http.ResponseWriter, r *http.Request, providerID, configID string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		status, contentType, respBody := service.PaymentNotificationResponse(providerID, false)
		writePaymentNotify(w, status, contentType, respBody)
		return
	}
	if len(body) == 0 && r.Method == http.MethodPost {
		_ = r.ParseForm()
		body = []byte(r.Form.Encode())
	}
	if err := service.AcceptPaymentNotification(providerID, configID, r.Header.Clone(), body); err != nil {
		status, contentType, respBody := service.PaymentNotificationResponse(providerID, false)
		writePaymentNotify(w, status, contentType, respBody)
		return
	}
	status, contentType, respBody := service.PaymentNotificationResponse(providerID, true)
	writePaymentNotify(w, status, contentType, respBody)
}

func writePaymentNotify(w http.ResponseWriter, status int, contentType, body string) {
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(status)
	if body != "" {
		_, _ = w.Write([]byte(body))
	}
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

func AdminPaymentProviders(w http.ResponseWriter, r *http.Request) {
	result, err := service.AdminPaymentProviders()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminUpdatePaymentProviderConfig(w http.ResponseWriter, r *http.Request, providerID string) {
	var request service.UpdatePaymentProviderConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求体无效")
		return
	}
	result, err := service.UpdatePaymentProviderConfig(providerID, request)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSyncPendingPaymentOrders(w http.ResponseWriter, r *http.Request) {
	result, err := service.AdminSyncPendingPaymentOrders(50)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminRunPaymentTradeBillReconciliation(w http.ResponseWriter, r *http.Request) {
	var request service.RunPaymentReconciliationRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求体无效")
		return
	}
	result, err := service.AdminRunPaymentTradeBillReconciliation(request)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func PublicPaymentSettings(w http.ResponseWriter, r *http.Request) {
	result, err := service.PublicPaymentSettings()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminPaymentReconciliationRuns(w http.ResponseWriter, r *http.Request) {
	q := parseQuery(r)
	if from := strings.TrimSpace(r.URL.Query().Get("from")); from != "" {
		q.Date = from
	}
	if to := strings.TrimSpace(r.URL.Query().Get("to")); to != "" {
		q.ToDate = to
	}
	if provider := strings.TrimSpace(r.URL.Query().Get("providerId")); provider != "" {
		q.Provider = provider
	}
	q.Normalize()
	runs, total, err := service.AdminListPaymentReconciliationRuns(q)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, paymentReconciliationRunsResponse{Runs: runs, Total: total, Page: q.Page, PageSize: q.PageSize})
}

func AdminPaymentReconciliationItems(w http.ResponseWriter, r *http.Request, runID string) {
	run, items, err := service.AdminPaymentReconciliationDetail(runID, strings.TrimSpace(r.URL.Query().Get("result")))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, paymentReconciliationItemsResponse{Run: run, Items: items, Total: len(items)})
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
