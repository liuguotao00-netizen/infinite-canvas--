package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOKConditionalReturns304WhenBodyUnchanged(t *testing.T) {
	payload := map[string]any{"version": 3, "items": []string{"a", "b"}}

	first := httptest.NewRecorder()
	OKConditional(first, httptest.NewRequest(http.MethodGet, "/x", nil), payload)
	if first.Code != http.StatusOK || first.Body.Len() == 0 {
		t.Fatalf("首次请求应返回完整响应: code=%d body=%d", first.Code, first.Body.Len())
	}
	etag := first.Header().Get("ETag")
	if etag == "" || first.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("缺少 ETag 或缓存策略: etag=%q cc=%q", etag, first.Header().Get("Cache-Control"))
	}

	second := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("If-None-Match", etag)
	OKConditional(second, req, payload)
	if second.Code != http.StatusNotModified || second.Body.Len() != 0 {
		t.Fatalf("内容未变应返回空体 304: code=%d body=%d", second.Code, second.Body.Len())
	}

	changed := httptest.NewRecorder()
	OKConditional(changed, req, map[string]any{"version": 4})
	if changed.Code != http.StatusOK || changed.Body.Len() == 0 {
		t.Fatalf("内容变化必须返回新响应: code=%d", changed.Code)
	}
	if changed.Header().Get("ETag") == etag {
		t.Fatal("内容变化后 ETag 必须变化")
	}
}

func TestETagMatchesHandlesWeakAndList(t *testing.T) {
	cases := []struct {
		header string
		etag   string
		want   bool
	}{
		{`"abc"`, `"abc"`, true},
		{`W/"abc"`, `"abc"`, true},
		{`"x", "abc"`, `"abc"`, true},
		{`*`, `"abc"`, true},
		{`"other"`, `"abc"`, false},
		{``, `"abc"`, false},
	}
	for _, c := range cases {
		if got := ETagMatches(c.header, c.etag); got != c.want {
			t.Fatalf("ETagMatches(%q,%q)=%v want %v", c.header, c.etag, got, c.want)
		}
	}
}

// TestOKConditionalOnlyReturns304ForGetAndHead 验证遵循 RFC 9110：仅 GET/HEAD 支持 304 条件响应，
// POST/PUT/DELETE 等写方法即使携带匹配的 If-None-Match 也必须返回 200 完整响应体，HEAD 200 不带体。
func TestOKConditionalOnlyReturns304ForGetAndHead(t *testing.T) {
	payload := map[string]any{"version": 7}
	seed := httptest.NewRecorder()
	OKConditional(seed, httptest.NewRequest(http.MethodGet, "/x", nil), payload)
	etag := seed.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag on GET")
	}

	// HEAD 命中 If-None-Match 返回 304 空体；未命中返回 200 空体。
	head304 := httptest.NewRecorder()
	headReq := httptest.NewRequest(http.MethodHead, "/x", nil)
	headReq.Header.Set("If-None-Match", etag)
	OKConditional(head304, headReq, payload)
	if head304.Code != http.StatusNotModified || head304.Body.Len() != 0 {
		t.Fatalf("HEAD matching ETag = %d len=%d, want 304/0", head304.Code, head304.Body.Len())
	}
	head200 := httptest.NewRecorder()
	OKConditional(head200, httptest.NewRequest(http.MethodHead, "/x", nil), payload)
	if head200.Code != http.StatusOK || head200.Body.Len() != 0 {
		t.Fatalf("HEAD uncached = %d len=%d, want 200/0", head200.Code, head200.Body.Len())
	}

	// POST/PUT/DELETE 绝不返回 304。
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/x", nil)
		req.Header.Set("If-None-Match", etag)
		OKConditional(rec, req, payload)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("%s must return 200 with body instead of 304: code=%d body=%d", method, rec.Code, rec.Body.Len())
		}
	}
}

// TestETagMatchesRejectsEmptyHeaderAndEmptyETag 验证空 ETag 与含空逗号项的 If-None-Match 绝不误判命中。
func TestETagMatchesRejectsEmptyHeaderAndEmptyETag(t *testing.T) {
	cases := []struct {
		header string
		etag   string
	}{
		{"", ""},
		{"   ", ""},
		{"a, ", ""},
		{"*", ""},
		{"W/", ""},
		{" , , ", `"abc"`},
	}
	for _, c := range cases {
		if ETagMatches(c.header, c.etag) {
			t.Fatalf("ETagMatches(%q, %q) = true, want false", c.header, c.etag)
		}
	}
}
