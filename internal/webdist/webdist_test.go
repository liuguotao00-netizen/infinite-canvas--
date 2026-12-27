package webdist

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func setupTestWebDist(t *testing.T) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	mustWrite := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	mustWrite("index.html", []byte("<!doctype html><html><body>SPA-ROOT</body></html>"))
	mustWrite("assets/app-hash123.js", []byte("console.log('asset-js');"))
	mustWrite("static/chunk-hash456.css", []byte("body{color:red}"))
	mustWrite("data.json", []byte(`{"ok":true}`))
	mustWrite("logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
	mustWrite("pixel.png", []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})

	// 写入预压缩的 .gz 文件，用于验证预压缩命中优先于实时压缩。
	var preBuf bytes.Buffer
	gz := gzip.NewWriter(&preBuf)
	_, _ = gz.Write([]byte("PRECOMPRESSED-JS-PAYLOAD"))
	_ = gz.Close()
	mustWrite("assets/pre-hash999.js", []byte("RAW-JS-PAYLOAD"))
	mustWrite("assets/pre-hash999.js.gz", preBuf.Bytes())

	r := gin.New()
	Mount(r, dir, func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"code": 1, "reason": "not_found"})
	})
	return r, dir
}

func assertSecurityHeaders(t *testing.T, h http.Header) {
	t.Helper()
	if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := h.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := h.Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Fatalf("Referrer-Policy = %q, want strict-origin-when-cross-origin", got)
	}
}

func gunzipBody(t *testing.T, raw []byte) string {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip.NewReader failed: %v", err)
	}
	defer reader.Close()
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read gunzip body failed: %v", err)
	}
	return string(out)
}

func TestMountIndexAndSPARoutesCacheAndSecurityHeaders(t *testing.T) {
	r, _ := setupTestWebDist(t)

	for _, path := range []string{"/", "/index.html", "/canvas/proj-1", "/assets", "/assets/", "/assets/anything-without-ext"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache, no-store, must-revalidate" {
			t.Fatalf("GET %s Cache-Control = %q, want no-cache, no-store, must-revalidate", path, got)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("GET %s Vary = %q, want contains Accept-Encoding", path, rec.Header().Get("Vary"))
		}
		assertSecurityHeaders(t, rec.Header())
		if !strings.Contains(rec.Body.String(), "SPA-ROOT") {
			t.Fatalf("GET %s body = %q, want SPA-ROOT", path, rec.Body.String())
		}
	}
}

func TestMountHashedAssetsImmutableCache(t *testing.T) {
	r, _ := setupTestWebDist(t)

	for _, path := range []string{"/assets/app-hash123.js", "/static/chunk-hash456.css"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Fatalf("GET %s Cache-Control = %q, want public, max-age=31536000, immutable", path, got)
		}
		assertSecurityHeaders(t, rec.Header())
	}
}

func TestMountMissingStaticAssetsReturnStrict404(t *testing.T) {
	r, _ := setupTestWebDist(t)

	missingPaths := []string{
		"/assets/old-chunk-deadbeef.js",
		"/static/missing.js",
		"/static/old-chunk-deadbeef.js",
		"/models/missing.glb",
		"/missing.js",
		"/missing.mjs",
		"/missing.css",
		"/missing.map",
		"/missing.wasm",
		"/img/missing.png",
		"/img/missing.jpg",
		"/img/missing.jpeg",
		"/img/missing.webp",
		"/img/missing.svg",
		"/favicon.ico",
		"/fonts/a.woff",
		"/fonts/a.woff2",
	}
	for _, path := range missingPaths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404 (body=%q)", path, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "SPA-ROOT") {
			t.Fatalf("GET %s unexpectedly fell back to index.html", path)
		}
		assertSecurityHeaders(t, rec.Header())
	}
}

func TestMountGzipPrecompressedAndLive(t *testing.T) {
	r, _ := setupTestWebDist(t)

	t.Run("预压缩 .gz 优先返回", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/pre-hash999.js", nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate, br")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("Vary = %q, want Accept-Encoding", rec.Header().Get("Vary"))
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
			t.Fatalf("Content-Type = %q, want javascript", rec.Header().Get("Content-Type"))
		}
		if got := gunzipBody(t, rec.Body.Bytes()); got != "PRECOMPRESSED-JS-PAYLOAD" {
			t.Fatalf("gunzip body = %q, want PRECOMPRESSED-JS-PAYLOAD", got)
		}
	})

	t.Run("无预压缩 .gz 时实时 gzip 压缩文本资源", func(t *testing.T) {
		for path, wantBody := range map[string]string{
			"/":                         "SPA-ROOT",
			"/assets/app-hash123.js":    "console.log('asset-js');",
			"/static/chunk-hash456.css": "body{color:red}",
			"/data.json":                `{"ok":true}`,
			"/logo.svg":                 `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", path, rec.Code)
			}
			if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
				t.Fatalf("GET %s Content-Encoding = %q, want gzip", path, got)
			}
			if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
				t.Fatalf("GET %s Vary = %q, want Accept-Encoding", path, rec.Header().Get("Vary"))
			}
			if got := gunzipBody(t, rec.Body.Bytes()); !strings.Contains(got, wantBody) {
				t.Fatalf("GET %s gunzip body = %q, want contains %q", path, got, wantBody)
			}
		}
	})

	t.Run("gzip;q=0 拒绝压缩时返回明文", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/app-hash123.js", nil)
		req.Header.Set("Accept-Encoding", "gzip;q=0, identity")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("Content-Encoding = %q, want empty", got)
		}
		if rec.Body.String() != "console.log('asset-js');" {
			t.Fatalf("body = %q, want raw js", rec.Body.String())
		}
	})

	t.Run("二进制图片不做 gzip 压缩", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/pixel.png", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("Content-Encoding = %q, want empty for png", got)
		}
	})

	t.Run("API 与非 GET/HEAD 请求保持走 apiNotFound", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
			t.Fatalf("GET /api/v1/unknown = %d %q", rec.Code, rec.Body.String())
		}

		postReq := httptest.NewRequest(http.MethodPost, "/canvas/1", nil)
		postRec := httptest.NewRecorder()
		r.ServeHTTP(postRec, postReq)
		if postRec.Code != http.StatusNotFound || !strings.Contains(postRec.Body.String(), `"not_found"`) {
			t.Fatalf("POST /canvas/1 = %d %q", postRec.Code, postRec.Body.String())
		}
	})
}
