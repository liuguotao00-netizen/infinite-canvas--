package admin

import (
	"net/http"
	"strings"

	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/httpx"
)

// AdminAuditEvents 管理端分页查询审计事件，支持时间范围、时区、动作、对象类型、操作者与关键字多维筛选。
func (endpoints Endpoints) AdminAuditEvents(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.AdminUseCases.ListAdminAuditEvents(r.Context(), parseAdminAuditEventsQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func parseAdminAuditEventsQuery(r *http.Request) audit.ListQuery {
	base := httpx.ParseQuery(r)
	q := r.URL.Query()
	return audit.ListQuery{
		StartAt:     strings.TrimSpace(q.Get("startAt")),
		EndAt:       strings.TrimSpace(q.Get("endAt")),
		TZ:          strings.TrimSpace(q.Get("tz")),
		Action:      strings.TrimSpace(q.Get("action")),
		TargetType:  strings.TrimSpace(q.Get("targetType")),
		ActorUserID: strings.TrimSpace(q.Get("actorUserId")),
		Keyword:     strings.TrimSpace(base.Keyword),
		Page:        base.Page,
		PageSize:    base.PageSize,
	}
}
