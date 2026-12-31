package analytics

import (
	"log/slog"
	"mfncanvas/internal/modules/analytics"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"time"
)

func (endpoints Endpoints) AdminAnalyticsOverview(w http.ResponseWriter, r *http.Request, analyticsQuery analytics.Query) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	overview, err := endpoints.Analytics.AdminAnalytics(r.Context(), usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, analyticsQuery)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, overview)
}

func (endpoints Endpoints) AdminModelPerformance(w http.ResponseWriter, r *http.Request, query analytics.ModelPerformanceQuery) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	report, err := endpoints.Analytics.AdminModelPerformance(r.Context(), usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, query)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, report)
}

func (endpoints Endpoints) AdminAnalyticsCSV(w http.ResponseWriter, r *http.Request, analyticsQuery analytics.Query) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	started := false
	err := endpoints.Analytics.WriteAdminAnalyticsCSV(r.Context(), w, usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, analyticsQuery, func() {
		started = true
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Disposition", "attachment; filename=analytics-"+time.Now().UTC().Format("20060102-150405")+".csv")
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	})
	if err == nil {
		return
	}
	if started {
		// 首字节已写出，无法再改状态码：只记录日志并中止流。
		slog.Warn("运营分析 CSV 流式导出中断", "err", err)
		return
	}
	httpx.FailError(w, err)
}
