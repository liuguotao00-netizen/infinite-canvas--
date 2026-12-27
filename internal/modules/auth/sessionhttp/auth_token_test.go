package sessionhttp

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

func assertUnauthorizedTokenErr(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected unauthorized error, got nil")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *kernel.AppError, got %T (%v)", err, err)
	}
	if appErr.Status != http.StatusUnauthorized || appErr.Reason != kernel.ReasonUnauthorized {
		t.Fatalf("appErr = status:%d reason:%q, want 401/%q", appErr.Status, appErr.Reason, kernel.ReasonUnauthorized)
	}
}

func TestParseRequestTokenPriorityAndStrictBearer(t *testing.T) {
	t.Run("nil request returns 401", func(t *testing.T) {
		token, source, err := ParseRequestToken(nil)
		if token != "" || source != TokenSourceNone {
			t.Fatalf("got token=%q source=%q, want empty", token, source)
		}
		assertUnauthorizedTokenErr(t, err)
	})

	t.Run("no auth header and no cookie returns empty without error", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/wallet", nil)
		token, source, err := ParseRequestToken(req)
		if err != nil || token != "" || source != TokenSourceNone {
			t.Fatalf("got (%q, %q, %v), want empty nil", token, source, err)
		}
	})

	t.Run("cookie fallback works when authorization header is absent", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/wallet", nil)
		req.AddCookie(&http.Cookie{Name: AccessTokenCookieName, Value: "  cookie-tok-1  "})
		token, source, err := ParseRequestToken(req)
		if err != nil || token != "cookie-tok-1" || source != TokenSourceCookie {
			t.Fatalf("got (%q, %q, %v), want (cookie-tok-1, cookie, nil)", token, source, err)
		}

		blankReq := httptest.NewRequest(http.MethodGet, "/api/wallet", nil)
		blankReq.AddCookie(&http.Cookie{Name: AccessTokenCookieName, Value: "   "})
		token, source, err = ParseRequestToken(blankReq)
		if err != nil || token != "" || source != TokenSourceNone {
			t.Fatalf("blank cookie got (%q, %q, %v), want empty nil", token, source, err)
		}
	})

	t.Run("valid bearer takes precedence over cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/wallet", nil)
		req.Header.Set("Authorization", "Bearer bearer-tok-1")
		req.AddCookie(&http.Cookie{Name: AccessTokenCookieName, Value: "cookie-tok-ignored"})
		token, source, err := ParseRequestToken(req)
		if err != nil || token != "bearer-tok-1" || source != TokenSourceBearer {
			t.Fatalf("got (%q, %q, %v), want (bearer-tok-1, bearer, nil)", token, source, err)
		}
	})

	t.Run("malformed or empty bearer never falls back to valid cookie", func(t *testing.T) {
		cases := []struct {
			name    string
			headers []string
		}{
			{name: "lowercase scheme", headers: []string{"bearer tok-1"}},
			{name: "wrong scheme", headers: []string{"Basic dXNlcjpwYXNz"}},
			{name: "empty header value", headers: []string{""}},
			{name: "empty token after Bearer", headers: []string{"Bearer "}},
			{name: "bare Bearer without space", headers: []string{"Bearer"}},
			{name: "leading extra space", headers: []string{"Bearer  tok-1"}},
			{name: "token contains space", headers: []string{"Bearer tok 1"}},
			{name: "token contains tab", headers: []string{"Bearer tok\t1"}},
			{name: "duplicate authorization headers", headers: []string{"Bearer tok-1", "Bearer tok-2"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, "/api/wallet", nil)
				for _, h := range tc.headers {
					req.Header.Add("Authorization", h)
				}
				// 同时挂载有效 Cookie，验证绝不回退到 Cookie。
				req.AddCookie(&http.Cookie{Name: AccessTokenCookieName, Value: "valid-cookie-must-not-be-used"})
				token, source, err := ParseRequestToken(req)
				if token != "" || source != TokenSourceNone {
					t.Fatalf("got token=%q source=%q, want empty", token, source)
				}
				assertUnauthorizedTokenErr(t, err)
			})
		}
	})
}

func TestSetAndClearAuthCookiesAttributes(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("ENV", "")
	t.Setenv("RENDER", "")
	prevBaseURL := config.Cfg.PublicBaseURL
	t.Cleanup(func() {
		config.Cfg.PublicBaseURL = prevBaseURL
	})
	config.Cfg.PublicBaseURL = "http://localhost:8080"

	t.Run("set auth cookies in dev http mode", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", nil)
		rec := httptest.NewRecorder()
		SetAuthCookies(rec, req, " access-1 ", " refresh-1 ", 900, 604800)

		cookies := rec.Result().Cookies()
		if len(cookies) != 2 {
			t.Fatalf("cookies count = %d, want 2", len(cookies))
		}
		byName := map[string]*http.Cookie{}
		for _, c := range cookies {
			byName[c.Name] = c
		}
		access := byName[AccessTokenCookieName]
		refresh := byName[RefreshTokenCookieName]
		if access == nil || access.Value != "access-1" || access.Path != "/api" || access.MaxAge != 900 || !access.HttpOnly || access.SameSite != http.SameSiteLaxMode || access.Secure {
			t.Fatalf("unexpected access cookie: %+v", access)
		}
		if refresh == nil || refresh.Value != "refresh-1" || refresh.Path != "/api/auth" || refresh.MaxAge != 604800 || !refresh.HttpOnly || refresh.SameSite != http.SameSiteLaxMode || refresh.Secure {
			t.Fatalf("unexpected refresh cookie: %+v", refresh)
		}
	})

	t.Run("secure attribute enabled via TLS, https PublicBaseURL, or production env", func(t *testing.T) {
		tlsReq := httptest.NewRequest(http.MethodPost, "https://localhost/api/auth/login", nil)
		tlsReq.TLS = &tls.ConnectionState{}
		tlsRec := httptest.NewRecorder()
		SetAccessTokenCookie(tlsRec, tlsReq, "tls-tok", 60)
		if got := tlsRec.Result().Cookies(); len(got) != 1 || !got[0].Secure {
			t.Fatalf("TLS request must set Secure cookie: %+v", got)
		}

		config.Cfg.PublicBaseURL = "https://canvas.example.com"
		httpsRec := httptest.NewRecorder()
		SetRefreshTokenCookie(httpsRec, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil), "https-tok", 60)
		if got := httpsRec.Result().Cookies(); len(got) != 1 || !got[0].Secure {
			t.Fatalf("https PublicBaseURL must set Secure cookie: %+v", got)
		}

		config.Cfg.PublicBaseURL = "http://localhost:8080"
		t.Setenv("APP_ENV", "production")
		prodRec := httptest.NewRecorder()
		ClearAuthCookies(prodRec, httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil))
		for _, c := range prodRec.Result().Cookies() {
			if !c.Secure || c.MaxAge != -1 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("production cleared cookie invalid: %+v", c)
			}
		}
	})

	t.Run("empty token or non-positive maxAge clears cookie and nil writer is safe", func(t *testing.T) {
		SetAuthCookies(nil, nil, "tok", "ref", 60, 60)
		ClearAuthCookies(nil, nil)

		req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		rec := httptest.NewRecorder()
		SetAccessTokenCookie(rec, req, "   ", 300)
		SetRefreshTokenCookie(rec, req, "tok", 0)
		cookies := rec.Result().Cookies()
		if len(cookies) != 2 {
			t.Fatalf("expected 2 cleared cookies, got %d", len(cookies))
		}
		for _, c := range cookies {
			if c.Value != "" || c.MaxAge != -1 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("expected cleared cookie attributes, got %+v", c)
			}
		}
	})
}
