package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const bridgeOutputAddress = "127.0.0.1:8189"

type localOutput struct {
	ResultID  string    `json:"resultId"`
	Filename  string    `json:"filename"`
	Subfolder string    `json:"subfolder,omitempty"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"createdAt,omitempty"`
}

func (store *recoveryStore) saveLocalOutput(output localOutput) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if output.CreatedAt.IsZero() {
		output.CreatedAt = time.Now().UTC()
	}
	return writeJSONAtomic(
		recoveryFilename(store.outputsDir, output.ResultID),
		output,
	)
}

func (store *recoveryStore) loadLocalOutput(resultID string) (localOutput, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	var output localOutput
	err := readJSONFile(
		recoveryFilename(store.outputsDir, resultID),
		&output,
	)
	return output, err
}

func newOutputSessionToken() (string, error) {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

// signLocalOutput 使用进程级高熵会话 Token 为单个 resultID 计算 HMAC-SHA256 签名，
// 保持 URL 路径 /outputs/<resultID> 不变以兼容前端媒体存储键解析。
func signLocalOutput(sessionToken, resultID string) string {
	mac := hmac.New(sha256.New, []byte(sessionToken))
	_, _ = mac.Write([]byte("output:" + resultID))
	return hex.EncodeToString(mac.Sum(nil))
}

func bridgeOutputURL(resultID, sessionToken string) string {
	base := "http://" + bridgeOutputAddress + "/outputs/" + resultID
	if strings.TrimSpace(sessionToken) == "" {
		return base
	}
	return base + "?sig=" + signLocalOutput(sessionToken, resultID)
}

func newLocalOutputID() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func startOutputServer(options bridgeOptions, store *recoveryStore, wg *sync.WaitGroup) (*http.Server, error) {
	listener, err := net.Listen("tcp", bridgeOutputAddress)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	serve := func(w http.ResponseWriter, r *http.Request) {
		serveLocalOutput(w, r, options, store)
	}
	mux.HandleFunc("/outputs/", serve)
	mux.HandleFunc("/upload", serve)
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := server.Serve(listener); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge 本地结果服务失败：%v\n", err)
		}
	}()
	return server, nil
}

func constantTimeStringEqual(left, right string) bool {
	if len(left) == 0 || len(left) != len(right) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

func extractHeaderOutputToken(r *http.Request) (string, bool) {
	if headerToken := strings.TrimSpace(r.Header.Get("X-Bridge-Output-Token")); headerToken != "" {
		return headerToken, true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:]), true
	}
	return "", false
}

func authorizeLocalOutput(r *http.Request, sessionToken, resultID string) bool {
	if strings.TrimSpace(sessionToken) == "" {
		return false
	}
	if token, provided := extractHeaderOutputToken(r); provided {
		return constantTimeStringEqual(token, sessionToken)
	}
	if resultID != "" {
		sig := strings.TrimSpace(r.URL.Query().Get("sig"))
		if sig != "" {
			expected := signLocalOutput(sessionToken, resultID)
			return hmac.Equal([]byte(sig), []byte(expected))
		}
	}
	return false
}

func serveLocalOutput(
	w http.ResponseWriter,
	r *http.Request,
	options bridgeOptions,
	store *recoveryStore,
) {
	// 仅接受来自本机回环地址的连接（双重校验 127.0.0.1 绑定，防止代理/转发出站被滥用）。
	if !remoteAddressLoopback(r.RemoteAddr) {
		http.Error(w, "仅允许本机访问", http.StatusForbidden)
		return
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if strings.EqualFold(origin, "null") {
		http.Error(w, "不允许的来源", http.StatusForbidden)
		return
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" && !localOutputRefererAllowed(referer, options) {
		http.Error(w, "不允许的来源", http.StatusForbidden)
		return
	}
	if origin != "" {
		if !localOutputOriginAllowed(origin, options) {
			http.Error(w, "不允许的来源", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Add("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, If-Range, Range, Authorization, X-Bridge-Output-Token")
		w.Header().Set(
			"Access-Control-Expose-Headers",
			"Accept-Ranges, Content-Disposition, Content-Length, Content-Range, Content-Type, ETag, Last-Modified",
		)
		if strings.EqualFold(
			r.Header.Get("Access-Control-Request-Private-Network"),
			"true",
		) {
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
		}
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	sessionToken := store.sessionToken()
	if r.Method == http.MethodPost && r.URL.Path == "/upload" {
		if origin == "" {
			http.Error(w, "不允许的来源", http.StatusForbidden)
			return
		}
		// 强制校验本地会话 Token，缺失或错误一律 401，防止同源脚本/本地未授权进程绕过上传。
		token, provided := extractHeaderOutputToken(r)
		if strings.TrimSpace(sessionToken) == "" || !provided || !constantTimeStringEqual(token, sessionToken) {
			http.Error(w, "缺少或无效的本地访问凭证", http.StatusUnauthorized)
			return
		}
		contentType := r.Header.Get("Content-Type")
		limitedBody := http.MaxBytesReader(w, r.Body, maxReferenceBytes+1)
		filename, err := uploadComfyMediaStream(
			r.Context(),
			options.Comfy,
			randomID()+extensionForMime(contentType),
			contentType,
			limitedBody,
			maxReferenceBytes,
		)
		if err != nil {
			if errors.Is(err, errEmptyReference) || errors.Is(err, errReferenceTooLarge) {
				http.Error(w, "参考视频为空、读取失败或超过 64MB", http.StatusBadRequest)
				return
			}
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				http.Error(w, "参考视频为空、读取失败或超过 64MB", http.StatusBadRequest)
				return
			}
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		_, _ = fmt.Fprint(w, "comfy:"+filename)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		http.Error(w, "不支持的请求方法", http.StatusMethodNotAllowed)
		return
	}

	resultID := strings.TrimPrefix(r.URL.Path, "/outputs/")
	if !validLocalOutputID(resultID) {
		http.NotFound(w, r)
		return
	}
	if !authorizeLocalOutput(r, sessionToken, resultID) {
		http.Error(w, "缺少或无效的本地输出访问签名", http.StatusUnauthorized)
		return
	}
	output, err := store.loadLocalOutput(resultID)
	if err != nil || output.ResultID != resultID || output.Filename == "" {
		http.NotFound(w, r)
		return
	}
	proxyComfyOutputView(w, r, options.Comfy, output)
}

// proxyComfyOutputView 将 /outputs/:id 透明代理到 ComfyUI /view：
// HEAD 请求直接向上游发 HEAD，不强行改发 GET 截断 body 毁坏 keep-alive 连接；
// 若极少数上游不支持 HEAD（405/501），则回退 Range: bytes=0-0 并完整排空 1 字节响应体还原头信息。
func proxyComfyOutputView(w http.ResponseWriter, r *http.Request, comfy string, output localOutput) {
	query := url.Values{
		"filename":  {output.Filename},
		"subfolder": {output.Subfolder},
		"type":      {firstNonEmpty(output.Type, "output")},
	}
	targetURL := strings.TrimRight(comfy, "/") + "/view?" + query.Encode()

	doUpstream := func(method string, extraRange string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(r.Context(), method, targetURL, nil)
		if err != nil {
			return nil, err
		}
		if extraRange != "" {
			req.Header.Set("Range", extraRange)
		} else {
			for _, name := range []string{"Range", "If-Range"} {
				if value := r.Header.Get(name); value != "" {
					req.Header.Set(name, value)
				}
			}
		}
		return comfyHTTP.Do(req)
	}

	response, err := doUpstream(r.Method, "")
	if err != nil {
		http.Error(w, "无法读取 ComfyUI 本地结果", http.StatusBadGateway)
		return
	}

	fallbackRangeHead := false
	if r.Method == http.MethodHead && (response.StatusCode == http.StatusMethodNotAllowed || response.StatusCode == http.StatusNotImplemented) {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		_ = response.Body.Close()
		response, err = doUpstream(http.MethodGet, "bytes=0-0")
		if err != nil {
			http.Error(w, "无法读取 ComfyUI 本地结果", http.StatusBadGateway)
			return
		}
		fallbackRangeHead = true
	}
	defer func() {
		if r.Method == http.MethodHead {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		}
		_ = response.Body.Close()
	}()

	for _, name := range []string{
		"Accept-Ranges",
		"Content-Disposition",
		"Content-Length",
		"Content-Range",
		"Content-Type",
		"ETag",
		"Last-Modified",
	} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	statusCode := response.StatusCode
	if fallbackRangeHead && statusCode == http.StatusPartialContent {
		if total := totalLengthFromContentRange(response.Header.Get("Content-Range")); total != "" {
			w.Header().Set("Content-Length", total)
		}
		w.Header().Del("Content-Range")
		statusCode = http.StatusOK
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", mimeForName(output.Filename))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(statusCode)
	if r.Method == http.MethodGet {
		_, _ = io.Copy(w, response.Body)
	}
}

func totalLengthFromContentRange(header string) string {
	idx := strings.LastIndexByte(header, '/')
	if idx < 0 || idx+1 >= len(header) {
		return ""
	}
	total := strings.TrimSpace(header[idx+1:])
	if total == "" || total == "*" {
		return ""
	}
	return total
}

func validLocalOutputID(value string) bool {
	if len(value) < 16 || len(value) > 64 {
		return false
	}
	for _, character := range value {
		if (character < '0' || character > '9') &&
			(character < 'a' || character > 'f') &&
			(character < 'A' || character > 'F') {
			return false
		}
	}
	return true
}

// canonicalOrigin 规范化 HTTP(S) Origin（统一小写协议/主机并折算默认 80/443 端口），拒绝含路径/凭据的非法源。
func canonicalOrigin(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.User != nil || parsed.Hostname() == "" {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port, true
	}
	return scheme + "://" + host, true
}

// localOutputOriginAllowed 将允许访问本地输出服务的 Origin 严格收窄为：
// 1. 已配置的 options.Server 同源；
// 2. 显式配置在 options.AllowedOrigins（--allowed-origins / COMFY_BRIDGE_ALLOWED_ORIGINS）中的开发源；
// 不再无条件放行任意 localhost:* / 127.0.0.1:* 端口。
func localOutputOriginAllowed(origin string, options bridgeOptions) bool {
	normalizedOrigin, ok := canonicalOrigin(origin)
	if !ok {
		return false
	}
	if serverOrigin, ok := canonicalOrigin(options.Server); ok && normalizedOrigin == serverOrigin {
		return true
	}
	for _, allowed := range options.AllowedOrigins {
		if candidate, ok := canonicalOrigin(allowed); ok && normalizedOrigin == candidate {
			return true
		}
	}
	return false
}

func remoteAddressLoopback(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func localOutputRefererAllowed(referer string, options bridgeOptions) bool {
	parsed, err := url.Parse(strings.TrimSpace(referer))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	return localOutputOriginAllowed(parsed.Scheme+"://"+parsed.Host, options)
}
