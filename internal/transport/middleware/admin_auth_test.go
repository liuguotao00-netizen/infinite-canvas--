package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestAdminAuthDistinguishesUnauthenticatedAndForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	lookup := func(_ context.Context, token string) (usersdto.AuthUser, bool) {
		switch token {
		case "user-token":
			return usersdto.AuthUser{ID: "u1", Role: usersdto.UserRoleUser}, true
		case "admin-token":
			return usersdto.AuthUser{ID: "a1", Role: usersdto.UserRoleAdmin}, true
		default:
			return usersdto.AuthUser{}, false
		}
	}
	check := func(token string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/admin", nil)
		if token != "" {
			c.Request.Header.Set("Authorization", "Bearer "+token)
		}
		AdminAuth(lookup, c)
		if rec.Code != want {
			t.Fatalf("token=%q status=%d want=%d body=%s", token, rec.Code, want, rec.Body.String())
		}
	}
	check("", http.StatusUnauthorized)
	check("user-token", http.StatusForbidden)
	check("admin-token", http.StatusOK)
}
