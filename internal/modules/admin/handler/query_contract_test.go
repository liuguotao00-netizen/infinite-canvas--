package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseAdminChannelModelsSearchAndFilters(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/admin/channels/models?q=seedream&capability=image&channelId=ch-1&enabled=1", nil)
	query := parseAdminChannelModelsQuery(request)
	if query.Keyword != "seedream" || query.Capability != "image" || query.ChannelID != "ch-1" || query.Enabled == nil || !*query.Enabled {
		t.Fatalf("parsed query = %#v", query)
	}
	disabled := httptest.NewRequest(http.MethodGet, "/api/admin/channels/models?enabled=0", nil)
	q := parseAdminChannelModelsQuery(disabled)
	if q.Keyword != "" || q.Enabled == nil || *q.Enabled {
		t.Fatalf("disabled query = %#v", q)
	}
}

func TestAnalyticsQueryFromRequestIncludesModelSearch(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/admin/api-logs?model=seedream-3&channelId=ch-1&userId=u1&capability=image&from=2026-01-01&to=2026-01-02&tz=Asia%2FShanghai", nil)
	query := analyticsQueryFromRequest(request)
	if query.Model != "seedream-3" || query.ChannelID != "ch-1" || query.UserID != "u1" || query.Capability != "image" ||
		query.From != "2026-01-01" || query.To != "2026-01-02" || query.TZ != "Asia/Shanghai" {
		t.Fatalf("analytics query = %#v", query)
	}
}
