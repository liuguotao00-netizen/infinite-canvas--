package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAccessTokenFromHTTPRequestPrefersBearer(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/resources/x/file", nil)
	r.Header.Set("Authorization", "Bearer from-header")
	r.AddCookie(&http.Cookie{Name: AccessTokenCookieName, Value: "from-cookie"})
	if got := AccessTokenFromHTTPRequest(r); got != "from-header" {
		t.Fatalf("got %q", got)
	}
}

func TestAccessTokenFromHTTPRequestReadsCookie(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/resources/x/file", nil)
	r.AddCookie(&http.Cookie{Name: AccessTokenCookieName, Value: "from-cookie"})
	if got := AccessTokenFromHTTPRequest(r); got != "from-cookie" {
		t.Fatalf("got %q", got)
	}
}