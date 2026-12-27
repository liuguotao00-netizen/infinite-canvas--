package payment

import (
	"io"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

type createPaymentOrderRequest struct {
	ProductID      string `json:"productId"`
	ProviderID     string `json:"providerId"`
	Method         string `json:"method"`
	IdempotencyKey string `json:"idempotencyKey"`
}

// CreatePaymentOrder 创建支付订单（金额由服务端商品快照决定）。
func (endpoints Endpoints) CreatePaymentOrder(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var request createPaymentOrderRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	request.ProductID = strings.TrimSpace(request.ProductID)
	request.ProviderID = strings.TrimSpace(request.ProviderID)
	request.IdempotencyKey = strings.TrimSpace(request.IdempotencyKey)
	if request.ProductID == "" {
		httpx.Fail(w, "请选择充值商品（POST JSON：{\"productId\",\"providerId\",\"idempotencyKey\"}）")
		return
	}
	result, err := endpoints.PaymentUseCases.CreatePaymentOrder(r.Context(), user.ID, paymentsvc.CreatePaymentOrderRequest{
		ProductID: request.ProductID, ProviderID: request.ProviderID, Method: strings.TrimSpace(request.Method),
		IdempotencyKey: request.IdempotencyKey,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// ListPaymentProviders 列出已启用的支付通道。
func (endpoints Endpoints) ListPaymentProviders(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.PaymentUseCases.ListEnabledPaymentProviders()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// RefreshPaymentOrderPay 主动查询未支付订单并返回最新支付参数。
func (endpoints Endpoints) RefreshPaymentOrderPay(w http.ResponseWriter, r *http.Request, orderID string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	result, err := endpoints.PaymentUseCases.RefreshPaymentOrderPay(r.Context(), user.ID, orderID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// GetPaymentOrder 查询当前用户的支付订单。
func (endpoints Endpoints) GetPaymentOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	order, err := endpoints.PaymentUseCases.GetPaymentOrderForUser(user.ID, orderID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, order)
}

// PaymentNotify 接收第三方支付回调（原始报文保留给插件验签，硬限制 1 MiB）。
// GET 回调（如易支付等）直接提取 URL RawQuery 传给验签并校验长度上限，避免读取空 Body 导致验签失败。
func (endpoints Endpoints) PaymentNotify(w http.ResponseWriter, r *http.Request, providerID, configID string) {
	const maxPaymentNotifyBody = 1 << 20
	var body []byte
	if r.Method == http.MethodGet {
		if r.URL != nil {
			body = []byte(r.URL.RawQuery)
		}
		if len(body) > maxPaymentNotifyBody {
			status, contentType, respBody := endpoints.PaymentUseCases.PaymentNotificationResponse(providerID, false)
			writePaymentNotify(w, status, contentType, respBody)
			return
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, maxPaymentNotifyBody)
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			status, contentType, respBody := endpoints.PaymentUseCases.PaymentNotificationResponse(providerID, false)
			writePaymentNotify(w, status, contentType, respBody)
			return
		}
		if len(body) == 0 && r.Method == http.MethodPost {
			_ = r.ParseForm()
			body = []byte(r.Form.Encode())
		}
		if len(body) > maxPaymentNotifyBody {
			status, contentType, respBody := endpoints.PaymentUseCases.PaymentNotificationResponse(providerID, false)
			writePaymentNotify(w, status, contentType, respBody)
			return
		}
	}
	if err := endpoints.PaymentUseCases.AcceptPaymentNotification(r.Context(), providerID, configID, r.Header.Clone(), body); err != nil {
		status, contentType, respBody := endpoints.PaymentUseCases.PaymentNotificationResponse(providerID, false)
		writePaymentNotify(w, status, contentType, respBody)
		return
	}
	status, contentType, respBody := endpoints.PaymentUseCases.PaymentNotificationResponse(providerID, true)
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

// UserCreditsSummary 返回当前用户积分汇总。
func (endpoints Endpoints) UserCreditsSummary(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	summary, err := endpoints.PaymentUseCases.UserCreditsSummary(user.ID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, summary)
}

// UserPaymentOrders 分页列出当前用户的支付订单。
func (endpoints Endpoints) UserPaymentOrders(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	result, err := endpoints.PaymentUseCases.ListMyPaymentOrders(httpx.ParseQuery(r), user.ID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminPaymentOrders 管理端分页查询支付订单。
func (endpoints Endpoints) AdminPaymentOrders(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.PaymentUseCases.ListAdminPaymentOrders(httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminPaymentProviders 管理端列出全部支付通道及脱敏配置。
func (endpoints Endpoints) AdminPaymentProviders(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.PaymentUseCases.AdminPaymentProviders()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminUpdatePaymentProviderConfig 保存支付通道配置（脱敏留空保持旧密钥）。
func (endpoints Endpoints) AdminUpdatePaymentProviderConfig(w http.ResponseWriter, r *http.Request, providerID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var request paymentsvc.UpdatePaymentProviderConfigRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.PaymentUseCases.UpdatePaymentProviderConfig(actor, strings.TrimSpace(providerID), request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSyncPendingPaymentOrders 管理端批量同步待确认支付订单。
func (endpoints Endpoints) AdminSyncPendingPaymentOrders(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Limit int `json:"limit"`
	}
	if err := httpx.DecodeOptionalJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.PaymentUseCases.AdminSyncPendingPaymentOrders(r.Context(), request.Limit)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminRunPaymentTradeBillReconciliation 管理端触发指定日期对账。
func (endpoints Endpoints) AdminRunPaymentTradeBillReconciliation(w http.ResponseWriter, r *http.Request) {
	actorID := ""
	if endpoints.UserFromContext != nil {
		if actor, ok := endpoints.UserFromContext(r.Context()); ok {
			actorID = actor.ID
		}
	}
	var request paymentsvc.RunPaymentReconciliationRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.PaymentUseCases.AdminRunPaymentTradeBillReconciliation(r.Context(), actorID, request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// PublicPaymentSettings 返回公开支付设置。
func (endpoints Endpoints) PublicPaymentSettings(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.PaymentUseCases.PublicPaymentSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminPaymentReconciliationRuns 管理端分页查询对账批次。
func (endpoints Endpoints) AdminPaymentReconciliationRuns(w http.ResponseWriter, r *http.Request) {
	q := httpx.ParseQuery(r)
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
	runs, total, err := endpoints.PaymentUseCases.AdminListPaymentReconciliationRuns(q)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, paymentReconciliationRunsResponse{Runs: runs, Total: total, Page: q.Page, PageSize: q.PageSize})
}

// AdminPaymentReconciliationItems 管理端分页查看单个对账批次明细（返回真实 total）。
func (endpoints Endpoints) AdminPaymentReconciliationItems(w http.ResponseWriter, r *http.Request, runID string) {
	query := httpx.ParseQuery(r)
	run, items, total, page, pageSize, err := endpoints.PaymentUseCases.AdminPaymentReconciliationDetail(
		runID, strings.TrimSpace(r.URL.Query().Get("result")), query.Page, query.PageSize,
	)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, paymentReconciliationItemsResponse{Run: run, Items: items, Total: total, Page: page, PageSize: pageSize})
}

// AdminPaymentAnomalies 管理端分页查询支付异常。
func (endpoints Endpoints) AdminPaymentAnomalies(w http.ResponseWriter, r *http.Request) {
	query := httpx.ParseQuery(r)
	result, err := endpoints.PaymentUseCases.AdminListPaymentAnomalies(r.Context(), paymentsvc.PaymentAnomalyQuery{
		Status:     strings.TrimSpace(r.URL.Query().Get("status")),
		ProviderID: strings.TrimSpace(r.URL.Query().Get("providerId")),
		OrderID:    strings.TrimSpace(r.URL.Query().Get("orderId")),
		From:       strings.TrimSpace(r.URL.Query().Get("from")),
		To:         strings.TrimSpace(r.URL.Query().Get("to")),
		Page:       query.Page,
		PageSize:   query.PageSize,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminPaymentAnomaly 管理端支付异常详情。
func (endpoints Endpoints) AdminPaymentAnomaly(w http.ResponseWriter, r *http.Request, id string) {
	result, err := endpoints.PaymentUseCases.AdminPaymentAnomaly(r.Context(), id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminResolvePaymentAnomaly 管理端人工处理支付异常。
func (endpoints Endpoints) AdminResolvePaymentAnomaly(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var request paymentsvc.ResolvePaymentAnomalyRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.PaymentUseCases.AdminResolvePaymentAnomaly(r.Context(), actor.ID, id, request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSyncPaymentOrder 管理端同步单笔支付订单。
func (endpoints Endpoints) AdminSyncPaymentOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	order, err := endpoints.PaymentUseCases.AdminSyncPaymentOrder(r.Context(), orderID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, order)
}

// AdminClosePaymentOrder 管理端关闭单笔支付订单。
func (endpoints Endpoints) AdminClosePaymentOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	order, err := endpoints.PaymentUseCases.AdminClosePaymentOrder(r.Context(), orderID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, order)
}
