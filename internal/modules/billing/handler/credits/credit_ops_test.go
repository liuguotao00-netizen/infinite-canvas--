package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	"mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

type apiEnvelope struct {
	Code   int             `json:"code"`
	Reason string          `json:"reason"`
	Msg    string          `json:"msg"`
	Data   json.RawMessage `json:"data"`
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) apiEnvelope {
	t.Helper()
	var env apiEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response body %q: %v", rec.Body.String(), err)
	}
	return env
}

func unauthenticatedEndpoints() Endpoints {
	return Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{}, false
		},
	}
}

func authenticatedEndpoints(user AuthUser) Endpoints {
	return Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return user, true
		},
	}
}

func TestCreditOpsMembershipRedeemAndProductsRequireAuth(t *testing.T) {
	ep := unauthenticatedEndpoints()
	cases := []struct {
		name string
		call func(w http.ResponseWriter, r *http.Request)
	}{
		{"GetWallet", ep.GetWallet},
		{"WalletCheckin", ep.WalletCheckin},
		{"AdminReconcileBillingOrder", func(w http.ResponseWriter, r *http.Request) { ep.AdminReconcileBillingOrder(w, r, "ord-1") }},
		{"AdminSettleUncertainBillingOrder", func(w http.ResponseWriter, r *http.Request) { ep.AdminSettleUncertainBillingOrder(w, r, "ord-1") }},
		{"AdminRefundUncertainBillingOrder", func(w http.ResponseWriter, r *http.Request) { ep.AdminRefundUncertainBillingOrder(w, r, "ord-1") }},
		{"AdminRestoreRefundedBillingOrder", func(w http.ResponseWriter, r *http.Request) { ep.AdminRestoreRefundedBillingOrder(w, r, "ord-1") }},
		{"AdminBatchReviewBillingOrders", ep.AdminBatchReviewBillingOrders},
		{"MembershipStatus", ep.MembershipStatus},
		{"AdminSaveMembershipSales", ep.AdminSaveMembershipSales},
		{"AdminSaveStorageSales", ep.AdminSaveStorageSales},
		{"AdminSaveMembershipCard", func(w http.ResponseWriter, r *http.Request) { ep.AdminSaveMembershipCard(w, r, "month") }},
		{"AdminCreateRedeemBatch", ep.AdminCreateRedeemBatch},
		{"AdminRedeemBatches", ep.AdminRedeemBatches},
		{"AdminDisableRedeemBatch", func(w http.ResponseWriter, r *http.Request) { ep.AdminDisableRedeemBatch(w, r, "batch-1") }},
		{"RedeemCode", ep.RedeemCode},
		{"AdminTopupProducts", ep.AdminTopupProducts},
		{"AdminSaveTopupProduct", ep.AdminSaveTopupProduct},
		{"AdminDeleteTopupProduct", func(w http.ResponseWriter, r *http.Request) { ep.AdminDeleteTopupProduct(w, r, "prod-1") }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/test", bytes.NewBufferString(`{}`))
			rec := httptest.NewRecorder()
			tc.call(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401; body=%s", rec.Code, rec.Body.String())
			}
			env := decodeEnvelope(t, rec)
			if env.Code != 1 || env.Msg == "" {
				t.Fatalf("unexpected 401 envelope: %+v", env)
			}
		})
	}
}

func TestWalletAndAdminBillingQueriesEnvelope(t *testing.T) {
	ep := authenticatedEndpoints(AuthUser{ID: "u-wallet-1", Username: "alice", Role: UserRole("user")})

	var gotUserID string
	var gotQuery kernel.Query
	ep.CreditOpsUseCases.GetUserWallet = func(_ context.Context, userID string, q kernel.Query) (billingsvc.WalletSummary, error) {
		gotUserID = userID
		gotQuery = q
		return billingsvc.WalletSummary{
			Account:  billingdto.CreditAccount{UserID: userID, AvailableMicrocredits: 12_000_000},
			Total:    1,
			Page:     2,
			PageSize: 20,
			Entries:  []billingdto.CreditLedgerEntry{{ID: "led-1", UserID: userID, AmountMicrocredits: 12_000_000}},
		}, nil
	}
	req := httptest.NewRequest(http.MethodGet, "/api/wallet?page=2&pageSize=20&type=topup", nil)
	rec := httptest.NewRecorder()
	ep.GetWallet(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GetWallet status = %d body=%s", rec.Code, rec.Body.String())
	}
	if gotUserID != "u-wallet-1" || gotQuery.Page != 2 || gotQuery.PageSize != 20 || gotQuery.Type != "topup" {
		t.Fatalf("GetWallet forwarded user=%q query=%+v", gotUserID, gotQuery)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("GetWallet envelope = %+v", env)
	}
	var summary billingsvc.WalletSummary
	if err := json.Unmarshal(env.Data, &summary); err != nil || summary.Account.AvailableMicrocredits != 12_000_000 || len(summary.Entries) != 1 {
		t.Fatalf("GetWallet data = %s err=%v", string(env.Data), err)
	}

	// AdminBillingOrders 分页与筛选参数透传。
	var gotStatus, gotKeyword string
	var gotPage, gotPageSize int
	ep.CreditOpsUseCases.ListAdminBillingOrders = func(_ context.Context, status, keyword string, page, pageSize int) (billingsvc.AdminBillingOrderList, error) {
		gotStatus, gotKeyword, gotPage, gotPageSize = status, keyword, page, pageSize
		return billingsvc.AdminBillingOrderList{Total: 3}, nil
	}
	recOrders := httptest.NewRecorder()
	ep.AdminBillingOrders(recOrders, httptest.NewRequest(http.MethodGet, "/api/admin/billing/orders?status=uncertain&keyword=u1&page=3&pageSize=15", nil))
	if recOrders.Code != http.StatusOK || gotStatus != "uncertain" || gotKeyword != "u1" || gotPage != 3 || gotPageSize != 15 {
		t.Fatalf("AdminBillingOrders status=%d args=(%q,%q,%d,%d)", recOrders.Code, gotStatus, gotKeyword, gotPage, gotPageSize)
	}

	// 业务错误通过统一信封返回真实 HTTP 状态与顶层 reason。
	ep.CreditOpsUseCases.CheckinCredits = func(context.Context, string) (billingsvc.CheckinCreditsResult, error) {
		return billingsvc.CheckinCreditsResult{}, kernel.NewBusinessError(kernel.ReasonConflict, "今日已签到")
	}
	recCheckin := httptest.NewRecorder()
	ep.WalletCheckin(recCheckin, httptest.NewRequest(http.MethodPost, "/api/wallet/checkin", nil))
	if recCheckin.Code != http.StatusConflict {
		t.Fatalf("Checkin conflict status = %d, want 409", recCheckin.Code)
	}
	errEnv := decodeEnvelope(t, recCheckin)
	if errEnv.Code != 1 || errEnv.Reason != string(kernel.ReasonConflict) || errEnv.Msg != "今日已签到" {
		t.Fatalf("unexpected conflict envelope: %+v", errEnv)
	}
}

func TestRedeemAndMembershipValidationAndSuccess(t *testing.T) {
	admin := AuthUser{ID: "admin-1", Username: "root", Role: UserRole("admin")}
	ep := authenticatedEndpoints(admin)

	// 非法 JSON 统一在 DecodeJSON 返回 400 错误信封。
	badJSONCases := []struct {
		name string
		call func(w http.ResponseWriter, r *http.Request)
	}{
		{"RedeemCode", ep.RedeemCode},
		{"AdminCreateRedeemBatch", ep.AdminCreateRedeemBatch},
		{"AdminSaveMembershipSales", ep.AdminSaveMembershipSales},
		{"AdminSaveStorageSales", ep.AdminSaveStorageSales},
		{"AdminSaveMembershipCard", func(w http.ResponseWriter, r *http.Request) { ep.AdminSaveMembershipCard(w, r, "month") }},
		{"AdminSaveTopupProduct", ep.AdminSaveTopupProduct},
		{"AdminSettleUncertainBillingOrder", func(w http.ResponseWriter, r *http.Request) { ep.AdminSettleUncertainBillingOrder(w, r, "bo-1") }},
		{"AdminRefundUncertainBillingOrder", func(w http.ResponseWriter, r *http.Request) { ep.AdminRefundUncertainBillingOrder(w, r, "bo-1") }},
	}
	for _, tc := range badJSONCases {
		t.Run("bad-json-"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/test", bytes.NewBufferString("{bad-json"))
			rec := httptest.NewRecorder()
			tc.call(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s bad json status = %d, want 400; body=%s", tc.name, rec.Code, rec.Body.String())
			}
			env := decodeEnvelope(t, rec)
			if env.Code != 1 {
				t.Fatalf("%s bad json envelope = %+v", tc.name, env)
			}
		})
	}

	// RedeemCode 成功透传兑换码与客户端 IP。
	var gotCode, gotIP string
	ep.RedeemUseCases.RedeemCode = func(actor userprincipal.Actor, plainCode, clientIP string) (billingsvc.RedeemCodeResult, error) {
		gotCode, gotIP = plainCode, clientIP
		return billingsvc.RedeemCodeResult{
			AmountMicrocredits: 500_000,
			Pool:               billingdto.CreditPoolGeneral,
			Account:            billingdto.CreditAccountPublic{AvailableMicrocredits: 1_500_000},
		}, nil
	}
	redeemReq := httptest.NewRequest(http.MethodPost, "/api/redeem", bytes.NewBufferString(`{"code":"ABCD-1234"}`))
	redeemReq.RemoteAddr = "198.51.100.12:43210"
	redeemRec := httptest.NewRecorder()
	ep.RedeemCode(redeemRec, redeemReq)
	if redeemRec.Code != http.StatusOK || gotCode != "ABCD-1234" || gotIP != "198.51.100.12" {
		t.Fatalf("RedeemCode status=%d code=%q ip=%q body=%s", redeemRec.Code, gotCode, gotIP, redeemRec.Body.String())
	}
	if env := decodeEnvelope(t, redeemRec); env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("RedeemCode envelope = %+v", env)
	}

	// AdminDisableRedeemBatch 返回 {disabled: true}。
	ep.RedeemUseCases.AdminDisableRedeemBatch = func(_ userprincipal.Actor, batchID string) error {
		if batchID != "batch-9" {
			t.Fatalf("batchID = %q, want batch-9", batchID)
		}
		return nil
	}
	disableRec := httptest.NewRecorder()
	ep.AdminDisableRedeemBatch(disableRec, httptest.NewRequest(http.MethodPost, "/api/admin/redeem/batches/batch-9/disable", nil), "batch-9")
	if disableRec.Code != http.StatusOK {
		t.Fatalf("AdminDisableRedeemBatch status = %d", disableRec.Code)
	}
	var disabled disabledResponse
	if err := json.Unmarshal(decodeEnvelope(t, disableRec).Data, &disabled); err != nil || !disabled.Disabled {
		t.Fatalf("AdminDisableRedeemBatch data = %s err=%v", disableRec.Body.String(), err)
	}

	// 会员状态与保存卡片透传 term 与配置。
	ep.MembershipUseCases.GetMembershipStatus = func(actor userprincipal.Actor) (billingdto.MembershipStatusView, error) {
		return billingdto.MembershipStatusView{SalesEnabled: true, EffectiveGroup: "vip", BaseGroup: "default"}, nil
	}
	msRec := httptest.NewRecorder()
	ep.MembershipStatus(msRec, httptest.NewRequest(http.MethodGet, "/api/membership/status", nil))
	if msRec.Code != http.StatusOK {
		t.Fatalf("MembershipStatus status = %d", msRec.Code)
	}

	var savedTerm string
	var savedCard billingdto.MembershipCard
	ep.MembershipUseCases.AdminSaveMembershipCard = func(_ userprincipal.Actor, term string, card billingdto.MembershipCard) (billingdto.MembershipCard, error) {
		savedTerm, savedCard = term, card
		return card, nil
	}
	cardRec := httptest.NewRecorder()
	ep.AdminSaveMembershipCard(cardRec, httptest.NewRequest(http.MethodPut, "/api/admin/membership/cards/month", bytes.NewBufferString(`{"term":"month","enabled":true,"currency":"CNY","amountFen":2900,"membershipGroup":"vip","durationDays":30,"name":"月卡"}`)), "month")
	if cardRec.Code != http.StatusOK || savedTerm != "month" || !savedCard.Enabled || savedCard.AmountFen != 2900 {
		t.Fatalf("AdminSaveMembershipCard status=%d term=%q card=%+v body=%s", cardRec.Code, savedTerm, savedCard, cardRec.Body.String())
	}

	// PublicTopupProducts 无需登录即可调用并 trim kind。
	var gotKind string
	ep.TopupProductUseCases.ListPublicTopupProducts = func(kind string) ([]billingdto.TopupProduct, error) {
		gotKind = kind
		return []billingdto.TopupProduct{{ID: "p-1", Name: "算力包", Kind: billingdto.TopupProductKindCredits}}, nil
	}
	pubRec := httptest.NewRecorder()
	ep.PublicTopupProducts(pubRec, httptest.NewRequest(http.MethodGet, "/api/topup/products?kind=%20credits%20", nil))
	if pubRec.Code != http.StatusOK || gotKind != "credits" {
		t.Fatalf("PublicTopupProducts status=%d kind=%q", pubRec.Code, gotKind)
	}
}
