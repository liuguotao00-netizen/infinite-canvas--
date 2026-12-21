package middleware

import (
	"mfncanvas/internal/modules/auth/sessionhttp"

	"net/http"
	"net/http/httptest"
	"testing"

	"mfncanvas/internal/platform/config"
)

func TestParseRequestTokenStrictBearerDoesNotFallbackCookie(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/tasks", nil)
	r.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "cookie-token"})
	r.Header.Set("Authorization", "Basic abc")
	token, source, err := sessionhttp.ParseRequestToken(r)
	if err == nil || token != "" || source != sessionhttp.TokenSourceNone {
		t.Fatalf("malformed Authorization must 401 without cookie fallback, got token=%q source=%q err=%v", token, source, err)
	}

	r.Header.Set("Authorization", "bearer token-1")
	if token, source, err := sessionhttp.ParseRequestToken(r); err == nil || token != "" || source != sessionhttp.TokenSourceNone {
		t.Fatalf("lowercase scheme must not be accepted as Bearer, got token=%q source=%q err=%v", token, source, err)
	}

	r.Header.Set("Authorization", "Bearer token-1")
	token, source, err = sessionhttp.ParseRequestToken(r)
	if err != nil || token != "token-1" || source != sessionhttp.TokenSourceBearer {
		t.Fatalf("bearer parse = %q %q %v", token, source, err)
	}

	r.Header.Set("Authorization", "Bearer   ")
	if _, _, err := sessionhttp.ParseRequestToken(r); err == nil {
		t.Fatal("empty bearer token must fail")
	}
	r.Header.Set("Authorization", "Bearer  token-1")
	if _, _, err := sessionhttp.ParseRequestToken(r); err == nil {
		t.Fatal("token containing whitespace must fail")
	}
	r.Header.Add("Authorization", "Bearer token-2")
	if _, _, err := sessionhttp.ParseRequestToken(r); err == nil {
		t.Fatal("multiple Authorization headers must fail")
	}
}

func TestParseRequestTokenCookieOnlyWhenAuthorizationMissing(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/tasks", nil)
	r.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "cookie-token"})
	token, source, err := sessionhttp.ParseRequestToken(r)
	if err != nil || token != "cookie-token" || source != sessionhttp.TokenSourceCookie {
		t.Fatalf("cookie parse = %q %q %v", token, source, err)
	}
}

func TestCookiesAttributes(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg.PublicBaseURL = ""
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "http://example.com/api/auth/login", nil)
	sessionhttp.SetAuthCookies(rec, r, "access-1", "refresh-1", 3600, 86400)
	cookies := rec.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("cookies = %d, want 2", len(cookies))
	}
	byName := map[string]*http.Cookie{}
	for _, c := range cookies {
		byName[c.Name] = c
	}
	access := byName[sessionhttp.AccessTokenCookieName]
	if access == nil || !access.HttpOnly || access.Path != "/api" || access.SameSite != http.SameSiteLaxMode {
		t.Fatalf("access cookie = %+v", access)
	}
	refresh := byName[sessionhttp.RefreshTokenCookieName]
	if refresh == nil || !refresh.HttpOnly || refresh.Path != "/api/auth" || refresh.SameSite != http.SameSiteLaxMode {
		t.Fatalf("refresh cookie = %+v", refresh)
	}

	rec = httptest.NewRecorder()
	sessionhttp.ClearAuthCookies(rec, r)
	cleared := rec.Result().Cookies()
	if len(cleared) != 2 {
		t.Fatal("clear must expire both cookies")
	}
	for _, cookie := range cleared {
		if cookie.Path == "" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
			t.Fatalf("cleared cookie attributes mismatch: %+v", cookie)
		}
	}
}

func TestValidateCSRFContract(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg.PublicBaseURL = "https://canvas.example.com"

	base := func(method, path string) *http.Request {
		return httptest.NewRequest(method, "https://canvas.example.com"+path, nil)
	}
	if err := ValidateCSRF(base(http.MethodPost, "/api/auth/login")); err == nil {
		t.Fatal("missing Origin/Referer must be rejected")
	}
	r := base(http.MethodPost, "/api/auth/login")
	r.Header.Set("Origin", "null")
	if err := ValidateCSRF(r); err == nil {
		t.Fatal("Origin null must be rejected")
	}
	r = base(http.MethodPost, "/api/auth/login")
	r.Header.Set("Origin", "https://evil.example.com")
	if err := ValidateCSRF(r); err == nil {
		t.Fatal("cross-origin must be rejected")
	}
	r = base(http.MethodPost, "/api/auth/login")
	r.Header.Set("Origin", "https://canvas.example.com")
	if err := ValidateCSRF(r); err != nil {
		t.Fatalf("same origin rejected: %v", err)
	}
	r = base(http.MethodPost, "/api/auth/login")
	r.Header.Set("Referer", "https://canvas.example.com/login")
	if err := ValidateCSRF(r); err != nil {
		t.Fatalf("same-origin referer rejected: %v", err)
	}
}

func TestRequestNeedsCSRF(t *testing.T) {
	login := httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/auth/login", nil)
	if !RequestNeedsCSRF(login) {
		t.Fatal("login writes cookies and must require CSRF")
	}
	bearer := httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/v1/tasks", nil)
	bearer.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "abc"})
	bearer.Header.Set("Authorization", "Bearer abc")
	if RequestNeedsCSRF(bearer) {
		t.Fatal("Bearer request must skip CSRF")
	}
	nonBearer := httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/v1/tasks", nil)
	nonBearer.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "abc"})
	nonBearer.Header.Set("Authorization", "bearer abc")
	if !RequestNeedsCSRF(nonBearer) {
		t.Fatal("non-exact Bearer scheme must not bypass CSRF")
	}
	read := httptest.NewRequest(http.MethodGet, "https://canvas.example.com/api/v1/tasks", nil)
	read.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "abc"})
	if RequestNeedsCSRF(read) {
		t.Fatal("safe method must skip CSRF")
	}
	machine := httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/auth/token", nil)
	if RequestNeedsCSRF(machine) {
		t.Fatal("machine token endpoint must skip CSRF")
	}
}
