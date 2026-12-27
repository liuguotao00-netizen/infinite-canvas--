package httpx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/platform/kernel"
)

// OKConditional 输出成功信封并支持 ETag 条件请求：
// 响应体内容不变时返回 304 且不带响应体，前端周期轮询（工作状态、审批列表等）在无变化时几乎零流量。
// ETag 由最终序列化字节的 SHA-256 摘要生成，调用方无需自行维护版本号；Cache-Control 固定为 private, no-cache，
// 浏览器每次必须携带 If-None-Match 回源校验，不会把过期状态当作新鲜数据复用。
func OKConditional(w http.ResponseWriter, r *http.Request, data any) {
	if w == nil {
		return
	}
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(Response{Code: kernel.CodeOK, Data: data, Msg: "ok"}); err != nil {
		FailError(w, err)
		return
	}
	sum := sha256.Sum256(body.Bytes())
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	h := w.Header()
	// 遵循 RFC 9110：仅 GET/HEAD 支持条件请求 304，非安全方法（POST/PUT/DELETE 等）不得返回 304。
	conditionalMethod := r != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead)
	if conditionalMethod {
		h.Set("ETag", etag)
		h.Set("Cache-Control", "private, no-cache")
		if ETagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", "application/json; charset=utf-8")
	}
	if h.Get("X-Content-Type-Options") == "" {
		h.Set("X-Content-Type-Options", "nosniff")
	}
	if h.Get("Referrer-Policy") == "" {
		h.Set("Referrer-Policy", "same-origin")
	}
	w.WriteHeader(http.StatusOK)
	if r != nil && r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body.Bytes())
}

// ETagMatches 判断 If-None-Match 是否命中当前 ETag（弱校验前缀与逗号列表均按规范处理，`*` 视为命中）。
// 空 ETag 或空候选段一律视为不命中，避免逗号尾随空项误匹配空串。
func ETagMatches(header, etag string) bool {
	normalize := func(value string) string {
		value = strings.TrimSpace(value)
		if len(value) >= 2 && strings.EqualFold(value[:2], "W/") {
			return strings.TrimSpace(value[2:])
		}
		return value
	}
	etag = normalize(etag)
	if etag == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = normalize(candidate)
		if candidate == "" {
			continue
		}
		if candidate == "*" || candidate == etag {
			return true
		}
	}
	return false
}
