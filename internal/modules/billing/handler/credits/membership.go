package billing

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// MembershipStatus 返回当前用户的会员状态、开放卡片与有效期。
func (endpoints Endpoints) MembershipStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.MembershipUseCases.GetMembershipStatus(actor.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveMembershipSales 管理员切换会员销售总开关（写审计）。
func (endpoints Endpoints) AdminSaveMembershipSales(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		SalesEnabled bool `json:"salesEnabled"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.MembershipUseCases.AdminSaveMembershipSales(actor.Actor(), req.SalesEnabled)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveStorageSales 管理员切换存储扩容销售总开关（写审计）。
func (endpoints Endpoints) AdminSaveStorageSales(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		SalesEnabled bool `json:"salesEnabled"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.MembershipUseCases.AdminSaveStorageSales(actor.Actor(), req.SalesEnabled)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveMembershipCard 管理员保存指定周期的会员卡片配置。
func (endpoints Endpoints) AdminSaveMembershipCard(w http.ResponseWriter, r *http.Request, term string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var card billingdto.MembershipCard
	if err := httpx.DecodeJSON(w, r, &card); err != nil {
		return
	}
	result, err := endpoints.MembershipUseCases.AdminSaveMembershipCard(actor.Actor(), term, card)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
