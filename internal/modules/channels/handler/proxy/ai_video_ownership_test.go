package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAIVideoContentNilOwnershipCheckerFailsClosed(t *testing.T) {
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u-1"}, true
		},
		OwnsVideoTask: nil,
	}
	req := httptest.NewRequest(http.MethodGet, "/api/ai/videos/vid-123/content", nil)
	rec := httptest.NewRecorder()
	endpoints.AIVideoContent(rec, req, "vid-123")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want 500 when OwnsVideoTask is nil", rec.Code)
	}
}
