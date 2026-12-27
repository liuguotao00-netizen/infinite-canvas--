package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRemoteAddressLoopback(t *testing.T) {
	for _, address := range []string{"127.0.0.1:5000", "[::1]:5000", "127.0.0.1"} {
		if !remoteAddressLoopback(address) {
			t.Fatalf("expected loopback for %q", address)
		}
	}
	for _, address := range []string{"192.168.1.10:5000", "10.0.0.2:1234", "8.8.8.8:80", ""} {
		if remoteAddressLoopback(address) {
			t.Fatalf("expected non-loopback for %q", address)
		}
	}
}

func TestLocalOutputOriginAndRefererNarrowed(t *testing.T) {
	options := bridgeOptions{
		Server:         "https://canvas.example.com",
		AllowedOrigins: []string{"http://localhost:5173"},
	}
	if !localOutputOriginAllowed("https://canvas.example.com", options) {
		t.Fatal("configured server origin should be allowed")
	}
	if !localOutputOriginAllowed("https://canvas.example.com:443", options) {
		t.Fatal("default port server origin should be normalized and allowed")
	}
	if !localOutputOriginAllowed("http://localhost:5173", options) {
		t.Fatal("explicitly configured dev origin should be allowed")
	}
	if !localOutputRefererAllowed("https://canvas.example.com/canvas/1", options) {
		t.Fatal("same-origin referer should be allowed")
	}
	if !localOutputRefererAllowed("http://localhost:5173/workspace", options) {
		t.Fatal("explicitly allowed dev referer should be allowed")
	}
	// 不再无条件放行任意 localhost:* / 127.0.0.1:* 端口！
	for _, rejected := range []string{
		"http://127.0.0.1:3000",
		"http://localhost:9999",
		"http://[::1]:5173",
		"https://evil.example",
		"null",
		"not-a-url",
		"",
	} {
		if localOutputOriginAllowed(rejected, options) {
			t.Fatalf("origin %q must be rejected", rejected)
		}
	}
	for _, referer := range []string{
		"http://127.0.0.1:3000/workspace",
		"https://evil.example/page",
		"null",
		"not-a-url",
		"",
	} {
		if localOutputRefererAllowed(referer, options) {
			t.Fatalf("referer %q should be rejected", referer)
		}
	}
}

func TestServeLocalOutputAuthAndHeadMethodPreservation(t *testing.T) {
	var headCalls, getCalls atomic.Int32
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/view" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodHead:
			headCalls.Add(1)
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", "1024")
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			getCalls.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png-bytes"))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer comfy.Close()

	store := newTestRecoveryStore(t)
	resultID := "0123456789abcdef0123456789abcdef"
	if err := store.saveLocalOutput(localOutput{
		ResultID: resultID,
		Filename: "out.png",
		Type:     "output",
	}); err != nil {
		t.Fatal(err)
	}
	options := bridgeOptions{
		Server: "https://canvas.example.com",
		Comfy:  comfy.URL,
	}

	// 1) 无签名且无会话 Token 必须返回 401。
	unauthReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8189/outputs/"+resultID, nil)
	unauthReq.RemoteAddr = "127.0.0.1:54321"
	unauthRec := httptest.NewRecorder()
	serveLocalOutput(unauthRec, unauthReq, options, store)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d, want 401", unauthRec.Code)
	}

	// 2) 错误签名返回 401。
	badSigReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8189/outputs/"+resultID+"?sig=deadbeef", nil)
	badSigReq.RemoteAddr = "127.0.0.1:54321"
	badSigRec := httptest.NewRecorder()
	serveLocalOutput(badSigRec, badSigReq, options, store)
	if badSigRec.Code != http.StatusUnauthorized {
		t.Fatalf("bad sig status = %d, want 401", badSigRec.Code)
	}

	// 3) 合法签名 URL（bridgeOutputURL）放行 HEAD，且直接向上游发 HEAD 而非强行改 GET。
	signedURL := bridgeOutputURL(resultID, store.sessionToken())
	parsedSigned, err := url.Parse(signedURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsedSigned.Path != "/outputs/"+resultID {
		t.Fatalf("signed URL path = %q, want /outputs/%s", parsedSigned.Path, resultID)
	}
	headReq := httptest.NewRequest(http.MethodHead, signedURL, nil)
	headReq.RemoteAddr = "127.0.0.1:54321"
	headRec := httptest.NewRecorder()
	serveLocalOutput(headRec, headReq, options, store)
	if headRec.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", headRec.Code)
	}
	if headRec.Header().Get("Content-Length") != "1024" {
		t.Fatalf("HEAD Content-Length = %q, want 1024", headRec.Header().Get("Content-Length"))
	}
	if headRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("HEAD X-Content-Type-Options = %q, want nosniff", headRec.Header().Get("X-Content-Type-Options"))
	}
	if headCalls.Load() != 1 || getCalls.Load() != 0 {
		t.Fatalf("HEAD must forward HEAD upstream without GET, head=%d get=%d", headCalls.Load(), getCalls.Load())
	}

	// 4) 通过 X-Bridge-Output-Token Header 鉴权访问 GET 放行并返回内容，且必须带 X-Content-Type-Options: nosniff。
	headerReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8189/outputs/"+resultID, nil)
	headerReq.RemoteAddr = "127.0.0.1:54321"
	headerReq.Header.Set("X-Bridge-Output-Token", store.sessionToken())
	headerRec := httptest.NewRecorder()
	serveLocalOutput(headerRec, headerReq, options, store)
	if headerRec.Code != http.StatusOK || headerRec.Body.String() != "png-bytes" {
		t.Fatalf("header auth GET failed: code=%d body=%q", headerRec.Code, headerRec.Body.String())
	}
	if headerRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("GET X-Content-Type-Options = %q, want nosniff", headerRec.Header().Get("X-Content-Type-Options"))
	}
}

func TestServeLocalOutputHeadFallsBackToRangeWhenUpstreamReturns405(t *testing.T) {
	var gotRange string
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		gotRange = r.Header.Get("Range")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 0-0/987654")
		w.Header().Set("Content-Length", "1")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("x"))
	}))
	defer comfy.Close()

	store := newTestRecoveryStore(t)
	resultID := "fedcba9876543210fedcba9876543210"
	_ = store.saveLocalOutput(localOutput{ResultID: resultID, Filename: "clip.mp4", Type: "output"})
	options := bridgeOptions{Server: "https://canvas.example.com", Comfy: comfy.URL}

	req := httptest.NewRequest(http.MethodHead, bridgeOutputURL(resultID, store.sessionToken()), nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	serveLocalOutput(rec, req, options, store)
	if rec.Code != http.StatusOK {
		t.Fatalf("fallback HEAD status = %d, want 200", rec.Code)
	}
	if gotRange != "bytes=0-0" {
		t.Fatalf("fallback upstream Range = %q, want bytes=0-0", gotRange)
	}
	if rec.Header().Get("Content-Length") != "987654" {
		t.Fatalf("fallback Content-Length = %q, want 987654", rec.Header().Get("Content-Length"))
	}
}

func TestServeLocalOutputUploadStreamsMultipartAndRejectsInvalidOriginOrToken(t *testing.T) {
	var receivedFilename string
	var receivedBody []byte
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/upload/image" {
			http.NotFound(w, r)
			return
		}
		reader, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		part, err := reader.NextPart()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		receivedFilename = part.FileName()
		receivedBody, _ = io.ReadAll(part)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "uploaded_" + receivedFilename})
	}))
	defer comfy.Close()

	store := newTestRecoveryStore(t)
	options := bridgeOptions{Server: "https://canvas.example.com", Comfy: comfy.URL}

	// 非法 localhost 来源拒绝。
	badOriginReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8189/upload", strings.NewReader("video-data"))
	badOriginReq.RemoteAddr = "127.0.0.1:54321"
	badOriginReq.Header.Set("Origin", "http://localhost:9999")
	badOriginRec := httptest.NewRecorder()
	serveLocalOutput(badOriginRec, badOriginReq, options, store)
	if badOriginRec.Code != http.StatusForbidden {
		t.Fatalf("bad origin upload status = %d, want 403", badOriginRec.Code)
	}

	// 合法 Origin 但缺失会话 Token 必须拒绝 401（禁止无凭证绕过上传）。
	missingTokenReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8189/upload", strings.NewReader("video-data"))
	missingTokenReq.RemoteAddr = "127.0.0.1:54321"
	missingTokenReq.Header.Set("Origin", "https://canvas.example.com")
	missingTokenRec := httptest.NewRecorder()
	serveLocalOutput(missingTokenRec, missingTokenReq, options, store)
	if missingTokenRec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token upload status = %d, want 401", missingTokenRec.Code)
	}

	// 合法 Origin + 错误会话 Token 拒绝 401。
	badTokenReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8189/upload", strings.NewReader("video-data"))
	badTokenReq.RemoteAddr = "127.0.0.1:54321"
	badTokenReq.Header.Set("Origin", "https://canvas.example.com")
	badTokenReq.Header.Set("X-Bridge-Output-Token", "wrong-token")
	badTokenRec := httptest.NewRecorder()
	serveLocalOutput(badTokenRec, badTokenReq, options, store)
	if badTokenRec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token upload status = %d, want 401", badTokenRec.Code)
	}

	// 合法 Origin + 合法会话 Token 正常流式上传。
	okReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8189/upload", bytes.NewReader([]byte("mp4-stream-body")))
	okReq.RemoteAddr = "127.0.0.1:54321"
	okReq.Header.Set("Origin", "https://canvas.example.com")
	okReq.Header.Set("X-Bridge-Output-Token", store.sessionToken())
	okReq.Header.Set("Content-Type", "video/mp4")
	okRec := httptest.NewRecorder()
	serveLocalOutput(okRec, okReq, options, store)
	if okRec.Code != http.StatusOK || !strings.HasPrefix(okRec.Body.String(), "comfy:uploaded_") {
		t.Fatalf("upload failed: code=%d body=%q", okRec.Code, okRec.Body.String())
	}
	if string(receivedBody) != "mp4-stream-body" || !strings.HasSuffix(receivedFilename, ".mp4") {
		t.Fatalf("streamed multipart mismatch: filename=%q body=%q", receivedFilename, string(receivedBody))
	}
}

func TestIsPrivateIPBlocksIPv6SpecialRanges(t *testing.T) {
	for _, raw := range []string{
		"::1", "::", "::7f00:1", "::10.0.0.1",
		"::ffff:127.0.0.1", "::ffff:7f00:1", "::ffff:100.64.0.1", "::ffff:0:127.0.0.1",
		"64:ff9b::127.0.0.1", "64:ff9b::7f00:1", "64:ff9b:1::10.0.0.1",
		"2002:7f00:1::1", "2001:0:4136:e378::1", "2001:2::1", "2001:db8::1",
		"100::1", "fc00::1", "fd12::1", "fe80::1", "fec0::1", "ff02::1",
	} {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("parse IP %q failed", raw)
		}
		if !isPrivateIP(ip) {
			t.Fatalf("comfy-bridge must block private/special IP %q", raw)
		}
	}
	for _, raw := range []string{"93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"} {
		if isPrivateIP(net.ParseIP(raw)) {
			t.Fatalf("public IP %q must not be blocked", raw)
		}
	}
}
