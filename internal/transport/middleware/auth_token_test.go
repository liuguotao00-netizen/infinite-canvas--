package middleware

import (
	"mfncanvas/internal/modules/auth/sessionhttp"

	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseRequestTokenPrefersBearer(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/resources/x/file", nil)
	r.Header.Set("Authorization", "Bearer from-header")
	r.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "from-cookie"})
	got, source, err := sessionhttp.ParseRequestToken(r)
	if err != nil || got != "from-header" || source != sessionhttp.TokenSourceBearer {
		t.Fatalf("got %q source=%q err=%v", got, source, err)
	}
}

func TestParseRequestTokenReadsCookie(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/resources/x/file", nil)
	r.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "from-cookie"})
	got, source, err := sessionhttp.ParseRequestToken(r)
	if err != nil || got != "from-cookie" || source != sessionhttp.TokenSourceCookie {
		t.Fatalf("got %q source=%q err=%v", got, source, err)
	}
}
