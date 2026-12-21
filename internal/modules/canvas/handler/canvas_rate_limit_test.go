package canvas

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	canvasmod "mfncanvas/internal/modules/canvas"
	canvassvc "mfncanvas/internal/modules/canvas/service"
)

func newCanvasHandlerWithRedis(t *testing.T, prefix string) (*Handler, *miniredis.Miniredis) {
	t.Helper()
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return &Handler{
		Rates: canvasmod.NewRateLimiterWithClient(client, prefix),
		CanvasProjectsUseCases: CanvasProjectsUseCases{
			CanvasOwnerKey: func(context.Context) (string, error) { return "owner-1", nil },
			RenameCanvasProject: func(context.Context, string, string) (json.RawMessage, error) {
				return json.RawMessage(`{"id":"c1","title":"ok"}`), nil
			},
			ChangeCanvasEditLease: func(context.Context, string, canvassvc.CanvasEditLeaseRequest) (canvassvc.CanvasEditLeaseResult, error) {
				return canvassvc.CanvasEditLeaseResult{ServerTime: "now"}, nil
			},
		},
	}, server
}

func TestCanvasWriteHandlerRateLimitRetryAfterAndKeyFamily(t *testing.T) {
	endpoints, _ := newCanvasHandlerWithRedis(t, "test")
	statuses := make([]int, 0, canvasRenameRateLimit+1)
	var retryAfter string
	for i := 0; i <= canvasRenameRateLimit; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/canvas-projects/c1", bytes.NewBufferString(`{"title":"t"}`))
		endpoints.RenameCanvasProject(rec, req, "c1")
		statuses = append(statuses, rec.Code)
		if rec.Code == http.StatusTooManyRequests {
			retryAfter = rec.Header().Get("Retry-After")
		}
	}
	if statuses[0] != http.StatusOK || statuses[canvasRenameRateLimit] != http.StatusTooManyRequests || retryAfter == "" {
		t.Fatalf("statuses=%v retry-after=%q", statuses, retryAfter)
	}
	// 不同路由族不共享配额。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/canvas-projects/c1/edit-lease", bytes.NewBufferString(`{"nodeId":"n1","sessionId":"s1","action":"acquire"}`))
	endpoints.ChangeCanvasEditLease(rec, req, "c1")
	if rec.Code != http.StatusOK {
		t.Fatalf("lease family should have independent quota: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCanvasWriteHandlerRateLimitFailsClosedWithoutRedis(t *testing.T) {
	endpoints := &Handler{
		Rates: canvasmod.NewRateLimiterWithClient(nil, "test"),
		CanvasProjectsUseCases: CanvasProjectsUseCases{
			CanvasOwnerKey: func(context.Context) (string, error) { return "owner-1", nil },
		},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/canvas-projects/c1", bytes.NewBufferString(`{"title":"t"}`))
	endpoints.RenameCanvasProject(rec, req, "c1")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("redis unavailable should fail closed with 503, got %d body=%s", rec.Code, rec.Body.String())
	}
}
