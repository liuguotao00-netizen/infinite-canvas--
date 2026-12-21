package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/httpx"
)

func TestComfyBridgeAuthRejectsCookieAndMissingToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	authenticate := func(_ context.Context, token string) (any, error) {
		if token != "good-token" {
			return nil, errCSRFFailed
		}
		return "bridge-identity", nil
	}
	engine := gin.New()
	engine.Use(ComfyBridgeAuth(authenticate))
	engine.POST("/bridge", func(c *gin.Context) {
		identity, ok := httpx.BridgeIdentity(c.Request.Context())
		if !ok || identity != "bridge-identity" {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusNoContent)
	})

	cases := []struct {
		name       string
		bearer     string
		withCookie bool
		wantStatus int
	}{
		{name: "missing token", wantStatus: http.StatusUnauthorized},
		{name: "wrong token", bearer: "bad-token", wantStatus: http.StatusUnauthorized},
		{name: "valid bearer", bearer: "good-token", wantStatus: http.StatusNoContent},
		{name: "cookie session must be rejected even with bearer", bearer: "good-token", withCookie: true, wantStatus: http.StatusUnauthorized},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/bridge", nil)
			if testCase.bearer != "" {
				request.Header.Set("Authorization", "Bearer "+testCase.bearer)
			}
			if testCase.withCookie {
				request.AddCookie(&http.Cookie{Name: "mfncanvas_access", Value: "user-session"})
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d body=%s", recorder.Code, testCase.wantStatus, recorder.Body.String())
			}
		})
	}
}
