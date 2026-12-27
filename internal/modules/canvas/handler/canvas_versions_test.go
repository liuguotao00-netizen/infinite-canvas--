package canvas

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	canvasmod "mfncanvas/internal/modules/canvas"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
)

func newVersionHandler(t *testing.T, rates *canvasmod.RateLimiter, create func(context.Context, string, canvassvc.CanvasMediaVersionCreateRequest) (canvassvc.CanvasMediaVersionRecord, error), del func(context.Context, string, string) error) *Handler {
	t.Helper()
	return &Handler{
		Rates: rates,
		CanvasVersionUseCases: CanvasVersionUseCases{
			CanvasOwnerKey: func(context.Context) (string, error) { return "owner-1", nil },
			ListCanvasMediaVersions: func(context.Context, string, string, int, int) (canvassvc.CanvasMediaVersionPage, error) {
				return canvassvc.CanvasMediaVersionPage{Items: []canvassvc.CanvasMediaVersionRecord{}}, nil
			},
			CreateCanvasMediaVersion: create,
			DeleteCanvasMediaVersion: del,
		},
	}
}

func TestCanvasVersionHandlerRateLimitAndLimits(t *testing.T) {
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	limiter := canvasmod.NewRateLimiterWithClient(client, "version-handler-test")
	calls := 0
	endpoints := newVersionHandler(t, limiter, func(context.Context, string, canvassvc.CanvasMediaVersionCreateRequest) (canvassvc.CanvasMediaVersionRecord, error) {
		calls++
		return canvassvc.CanvasMediaVersionRecord{ID: "v1", NodeID: "n1", Number: 1, Source: "generate", Media: json.RawMessage(`{"content":"https://cdn.example/v.png"}`)}, nil
	}, func(context.Context, string, string) error { return nil })
	body := []byte(`{"nodeId":"n1","source":"generate","media":{"content":"https://cdn.example/v.png"},"dedupKey":"k1"}`)
	statuses := make([]int, 0, canvasVersionRateLimit+1)
	var retryAfter string
	for i := 0; i <= canvasVersionRateLimit; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/canvas-projects/c1/versions", bytes.NewReader(body))
		endpoints.CreateCanvasVersion(rec, req, "c1")
		statuses = append(statuses, rec.Code)
		if rec.Code == http.StatusTooManyRequests {
			retryAfter = rec.Header().Get("Retry-After")
		}
	}
	if statuses[0] != http.StatusOK || statuses[canvasVersionRateLimit] != http.StatusTooManyRequests || retryAfter == "" {
		t.Fatalf("statuses=%v retry-after=%q", statuses, retryAfter)
	}
	if calls != canvasVersionRateLimit {
		t.Fatalf("rate limited requests must not reach use case, calls=%d", calls)
	}
	// 窗口恢复后删除与登记共用同一版本写配额族。
	server.FastForward(2 * time.Minute)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/canvas-projects/c1/versions/v1", nil)
	endpoints.DeleteCanvasVersion(rec, req, "c1", "v1")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete in fresh handler should pass, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCanvasVersionHandlerFailsClosedAndLimitsBody(t *testing.T) {
	endpoints := newVersionHandler(t, canvasmod.NewRateLimiterWithClient(nil, "version-closed"), func(context.Context, string, canvassvc.CanvasMediaVersionCreateRequest) (canvassvc.CanvasMediaVersionRecord, error) {
		return canvassvc.CanvasMediaVersionRecord{}, nil
	}, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/canvas-projects/c1/versions", bytes.NewBufferString(`{"nodeId":"n1","source":"generate","media":{"content":"x"}}`))
	endpoints.CreateCanvasVersion(rec, req, "c1")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("limiter unavailable must fail closed with 503, got %d body=%s", rec.Code, rec.Body.String())
	}

	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	bodyLimitHandler := newVersionHandler(t, canvasmod.NewRateLimiterWithClient(client, "version-body"), func(context.Context, string, canvassvc.CanvasMediaVersionCreateRequest) (canvassvc.CanvasMediaVersionRecord, error) {
		return canvassvc.CanvasMediaVersionRecord{}, nil
	}, nil)
	large := `{"nodeId":"n1","source":"generate","media":{"content":"https://cdn.example/` + strings.Repeat("a", canvasVersionBodyLimit) + `"}}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/canvas-projects/c1/versions", strings.NewReader(large))
	bodyLimitHandler.CreateCanvasVersion(rec, req, "c1")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "请求体超过大小限制") {
		t.Fatalf("oversized version body must be rejected: status=%d body=%s", rec.Code, rec.Body.String())
	}

	conflictHandler := newVersionHandler(t, canvasmod.NewRateLimiterWithClient(client, "version-conflict"), func(context.Context, string, canvassvc.CanvasMediaVersionCreateRequest) (canvassvc.CanvasMediaVersionRecord, error) {
		return canvassvc.CanvasMediaVersionRecord{}, canvassvc.CanvasMediaVersionConflict("父版本不存在，请先登记父版本")
	}, nil)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/canvas-projects/c1/versions", bytes.NewBufferString(`{"nodeId":"n1","source":"generate","media":{"content":"x"}}`))
	conflictHandler.CreateCanvasVersion(rec, req, "c1")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), string(kernel.ReasonCanvasFieldConflict)) {
		t.Fatalf("version conflict must map to 409 envelope: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
