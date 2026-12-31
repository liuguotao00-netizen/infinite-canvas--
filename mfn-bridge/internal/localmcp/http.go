package localmcp

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/protocol"
)

const (
	// DefaultHTTPAddr 为 `mfn mcp --transport http` 默认监听的纯 IP Loopback 地址。
	DefaultHTTPAddr = "127.0.0.1:8765"
	// DefaultHTTPPath 为 Streamable HTTP 默认路由路径。
	DefaultHTTPPath = "/mcp"

	headerSessionID      = "Mcp-Session-Id"
	maxMCPRequestBytes   = 8 << 20
	maxMCPBatchSize      = 20
	sessionCloseTimeout  = 5 * time.Second
	localMCPTokenFile    = "local_mcp_token"
	localMCPTokenMinSize = 16
)

// ValidateLoopbackAddr 强制校验 HTTP 监听地址必须绑定纯 IP Loopback（仅允许 127.0.0.1 或 ::1），
// 硬性拒绝 localhost、任意域名、0.0.0.0、:: 或局域网地址，彻底阻断 DNS Rebinding 与外网暴露。
func ValidateLoopbackAddr(addr string) (string, error) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		trimmed = DefaultHTTPAddr
	}
	host, port, err := net.SplitHostPort(trimmed)
	if err != nil {
		return "", fmt.Errorf("无效的监听地址 %q（需包含纯 IP 与端口，如 127.0.0.1:8765）: %w", addr, err)
	}
	if strings.TrimSpace(port) == "" {
		return "", fmt.Errorf("监听地址 %q 缺少端口", addr)
	}
	if !isStrictLoopbackIPHost(host) {
		return "", fmt.Errorf("安全策略拒绝监听地址 %q，仅允许纯 IP Loopback（127.0.0.1 或 ::1），禁止 localhost 及任意域名", addr)
	}
	return net.JoinHostPort(strings.TrimSpace(host), strings.TrimSpace(port)), nil
}

// isStrictLoopbackIPHost 仅允许纯 IP 字面量 127.0.0.1 或 ::1（严禁 localhost 与任何域名）。
func isStrictLoopbackIPHost(rawHost string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}
	// 去除 IPv6 方括号
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.Equal(net.ParseIP("127.0.0.1")) || ip.Equal(net.ParseIP("::1"))
}

// ValidateRequestHost 校验 HTTP Host 头仅允许纯 IP Loopback（127.0.0.1[:port] 或 [::1][:port]），
// 拒绝 localhost 及任意域名，阻断浏览器 DNS Rebinding 攻击。
func ValidateRequestHost(rawHost string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		return isStrictLoopbackIPHost(host)
	}
	return isStrictLoopbackIPHost(h)
}

// LoadOrCreateLocalMCPToken 读取或自动生成持久化在 ~/.mfn-bridge/local_mcp_token (0600) 的 32 字节高熵 Bearer Token。
func LoadOrCreateLocalMCPToken(homeDir string) (string, string, error) {
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return "", "", err
	}
	tokenPath := filepath.Join(homeDir, localMCPTokenFile)
	if raw, err := os.ReadFile(tokenPath); err == nil {
		tok := strings.TrimSpace(string(raw))
		if len(tok) >= localMCPTokenMinSize {
			_ = os.Chmod(tokenPath, 0o600)
			return tok, tokenPath, nil
		}
	}
	tok, err := protocol.GenerateOpaqueToken("mfnmcp_", 32)
	if err != nil {
		return "", "", err
	}
	tmp := tokenPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(tok+"\n"), 0o600); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmp, tokenPath); err != nil {
		_ = os.Remove(tmp)
		return "", "", err
	}
	_ = os.Chmod(tokenPath, 0o600)
	return tok, tokenPath, nil
}

// NormalizeHTTPPath 规范化 Streamable HTTP 挂载路径，确保以 `/` 开头。
func NormalizeHTTPPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return DefaultHTTPPath
	}
	if !strings.HasPrefix(trimmed, "/") {
		return "/" + trimmed
	}
	return trimmed
}

// ServeHTTP 在受五层零信任防线保护的纯 IP Loopback 地址上启动 MCP Streamable HTTP 服务。
func ServeHTTP(ctx context.Context, store *identity.Store, addr, path, explicitToken string) error {
	bindAddr, err := ValidateLoopbackAddr(addr)
	if err != nil {
		return err
	}
	mountPath := NormalizeHTTPPath(path)

	authToken := strings.TrimSpace(explicitToken)
	tokenPath := ""
	if authToken == "" {
		authToken, tokenPath, err = LoadOrCreateLocalMCPToken(store.Dir())
		if err != nil {
			return fmt.Errorf("初始化本地 HTTP MCP 鉴权令牌失败: %w", err)
		}
	}

	server, err := BuildServer(ctx, store)
	if err != nil {
		return err
	}

	handler := NewStreamableHTTPHandler(ctx, server, authToken)
	defer handler.Close()

	mux := http.NewServeMux()
	mux.Handle(mountPath, handler)

	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", bindAddr, err)
	}
	httpSrv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Fprintf(os.Stderr, "mfn-bridge HTTP MCP 已启动（纯 IP Loopback 零信任模式）:\n  Endpoint: http://%s%s\n  Header:   Authorization: Bearer %s\n", ln.Addr().String(), mountPath, authToken)
	if tokenPath != "" {
		fmt.Fprintf(os.Stderr, "  Token 文件: %s (0600)\n", tokenPath)
	}

	errCh := make(chan error, 1)
	go func() {
		if serveErr := httpSrv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), sessionCloseTimeout)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
		return nil
	case serveErr := <-errCh:
		return serveErr
	}
}

// StreamableHTTPHandler 实现带五层零信任防线的 MCP Streamable HTTP JSON-RPC 2.0 处理器：
//  1. 纯 IP Loopback Host 强校验（仅 127.0.0.1 / ::1，硬拒 localhost 与域名）；
//  2. 浏览器跨站请求硬拦截（拒绝任意非空 Origin 及非 none/same-origin 的 Sec-Fetch-Site）；
//  3. 强制 Bearer Token 常量时间鉴权（失败返 401）；
//  4. POST 强验 Content-Type: application/json（否则返 415）；
//  5. JSON-RPC Batch 数组上限 <= 20（否则返 400 / -32600）。
type StreamableHTTPHandler struct {
	baseCtx   context.Context
	server    *mcp.Server
	authToken string
	mu        sync.Mutex
	sessions  map[string]*httpMCPSession
	closed    bool
}

// NewStreamableHTTPHandler 创建强制 Bearer Token 鉴权的 Streamable HTTP 处理器。
func NewStreamableHTTPHandler(baseCtx context.Context, server *mcp.Server, authToken string) *StreamableHTTPHandler {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return &StreamableHTTPHandler{
		baseCtx:   baseCtx,
		server:    server,
		authToken: strings.TrimSpace(authToken),
		sessions:  make(map[string]*httpMCPSession),
	}
}

// Close 关闭所有活跃的 HTTP MCP 会话并释放内部连接。
func (h *StreamableHTTPHandler) Close() {
	h.mu.Lock()
	h.closed = true
	active := make([]*httpMCPSession, 0, len(h.sessions))
	for _, s := range h.sessions {
		active = append(active, s)
	}
	h.sessions = make(map[string]*httpMCPSession)
	h.mu.Unlock()

	for _, s := range active {
		_ = s.close()
	}
}

func (h *StreamableHTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	// 防线 1：强制纯 IP Loopback Host 校验（硬拒 localhost 与任何域名，阻断 DNS Rebinding）。
	if !ValidateRequestHost(r.Host) {
		writeJSONRPCError(w, http.StatusForbidden, -32600, "禁止非法 Host（仅允许 127.0.0.1 或 ::1）")
		return
	}

	// 防线 2：拦截任意浏览器跨站请求（拒绝任意非空 Origin 及非 none/same-origin 的 Sec-Fetch-Site）。
	if strings.TrimSpace(r.Header.Get("Origin")) != "" {
		writeJSONRPCError(w, http.StatusForbidden, -32600, "禁止携带 Origin 的跨站浏览器请求")
		return
	}
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "none" && sfs != "same-origin" {
		writeJSONRPCError(w, http.StatusForbidden, -32600, "禁止跨站 Sec-Fetch-Site 请求")
		return
	}

	// 防线 3：默认强制高熵 Bearer Token 常量时间鉴权（未配置令牌一律 fail-closed）。
	if !h.verifyBearerToken(r.Header.Get("Authorization")) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="mfn-local-mcp"`)
		writeJSONRPCError(w, http.StatusUnauthorized, -32600, "缺少或无效的 Bearer Token")
		return
	}

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Allow", "POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	case http.MethodDelete:
		if sid := strings.TrimSpace(r.Header.Get(headerSessionID)); sid != "" {
			h.deleteSession(sid)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPost:
		// 防线 4：POST 强验 Content-Type: application/json（阻断 HTML 表单简单请求绕过预检）。
		mediaType, _, parseErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if parseErr != nil || !strings.EqualFold(mediaType, "application/json") {
			writeJSONRPCError(w, http.StatusUnsupportedMediaType, -32600, "Content-Type 必须为 application/json")
			return
		}
		h.handlePost(w, r)
		return
	default:
		w.Header().Set("Allow", "POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
}

func (h *StreamableHTTPHandler) verifyBearerToken(authHeader string) bool {
	if h.authToken == "" {
		return false
	}
	trimmed := strings.TrimSpace(authHeader)
	const prefix = "bearer "
	if len(trimmed) <= len(prefix) || !strings.EqualFold(trimmed[:len(prefix)], prefix) {
		return false
	}
	got := strings.TrimSpace(trimmed[len(prefix):])
	if len(got) != len(h.authToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(h.authToken)) == 1
}

func (h *StreamableHTTPHandler) handlePost(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxMCPRequestBytes+1))
	if err != nil {
		writeJSONRPCError(w, http.StatusBadRequest, -32700, "读取请求体失败")
		return
	}
	if len(rawBody) > maxMCPRequestBytes {
		writeJSONRPCError(w, http.StatusRequestEntityTooLarge, -32600, "请求体超过上限")
		return
	}
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		writeJSONRPCError(w, http.StatusBadRequest, -32600, "空请求体")
		return
	}

	var rawItems []json.RawMessage
	isBatch := false
	if trimmed[0] == '[' {
		isBatch = true
		if err := json.Unmarshal(trimmed, &rawItems); err != nil {
			writeJSONRPCError(w, http.StatusBadRequest, -32700, "批量 JSON-RPC 解析失败")
			return
		}
		if len(rawItems) == 0 {
			writeJSONRPCError(w, http.StatusBadRequest, -32600, "批量 JSON-RPC 不能为空数组")
			return
		}
		// 防线 5：限制 JSON-RPC Batch 数组 <= 20，防止单次放大请求耗尽资源。
		if len(rawItems) > maxMCPBatchSize {
			writeJSONRPCError(w, http.StatusBadRequest, -32600, "批量 JSON-RPC 条数不能超过 20 条")
			return
		}
	} else {
		rawItems = []json.RawMessage{trimmed}
	}

	msgs := make([]jsonrpc.Message, 0, len(rawItems))
	for _, rawItem := range rawItems {
		msg, decErr := jsonrpc.DecodeMessage(rawItem)
		if decErr != nil {
			writeJSONRPCError(w, http.StatusBadRequest, -32700, "无效的 JSON-RPC 2.0 消息: "+decErr.Error())
			return
		}
		msgs = append(msgs, msg)
	}

	sess, sid, err := h.getOrCreateSession(strings.TrimSpace(r.Header.Get(headerSessionID)))
	if err != nil {
		writeJSONRPCError(w, http.StatusServiceUnavailable, -32000, err.Error())
		return
	}
	w.Header().Set(headerSessionID, sid)

	type pendingWait struct {
		key string
		ch  chan jsonrpc.Message
	}
	waits := make([]pendingWait, 0, len(msgs))
	for _, msg := range msgs {
		req, ok := msg.(*jsonrpc.Request)
		if ok && req.ID.IsValid() {
			key := idKey(req.ID)
			ch := sess.registerWaiter(key)
			waits = append(waits, pendingWait{key: key, ch: ch})
		}
		if sendErr := sess.enqueue(r.Context(), msg); sendErr != nil {
			for _, pw := range waits {
				sess.unregisterWaiter(pw.key)
			}
			writeJSONRPCError(w, http.StatusServiceUnavailable, -32000, "MCP 会话已关闭")
			return
		}
	}

	// 纯通知（无任何需要响应的 JSON-RPC Request）按规范返回 202 Accepted。
	if len(waits) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	encodedResponses := make([]json.RawMessage, 0, len(waits))
	for _, pw := range waits {
		select {
		case resp, ok := <-pw.ch:
			if !ok {
				writeJSONRPCError(w, http.StatusServiceUnavailable, -32000, "MCP 会话中断")
				return
			}
			enc, encErr := jsonrpc.EncodeMessage(resp)
			if encErr != nil {
				writeJSONRPCError(w, http.StatusInternalServerError, -32603, "编码 JSON-RPC 响应失败")
				return
			}
			encodedResponses = append(encodedResponses, json.RawMessage(enc))
		case <-r.Context().Done():
			sess.unregisterWaiter(pw.key)
			writeJSONRPCError(w, http.StatusRequestTimeout, -32000, "请求超时或已取消")
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if isBatch {
		_ = json.NewEncoder(w).Encode(encodedResponses)
		return
	}
	_, _ = w.Write(encodedResponses[0])
}

func (h *StreamableHTTPHandler) getOrCreateSession(requestedID string) (*httpMCPSession, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, "", errors.New("MCP HTTP 服务已关闭")
	}
	if requestedID != "" {
		if existing, ok := h.sessions[requestedID]; ok && !existing.isClosed() {
			return existing, requestedID, nil
		}
	}
	sid := requestedID
	if sid == "" {
		var err error
		sid, err = protocol.GenerateOpaqueToken("mcp_", 16)
		if err != nil {
			return nil, "", err
		}
	}
	sess := newHTTPMCPSession(sid)
	if _, err := h.server.Connect(h.baseCtx, sess, nil); err != nil {
		_ = sess.close()
		return nil, "", err
	}
	h.sessions[sid] = sess
	return sess, sid, nil
}

func (h *StreamableHTTPHandler) deleteSession(sid string) {
	h.mu.Lock()
	sess := h.sessions[sid]
	delete(h.sessions, sid)
	h.mu.Unlock()
	if sess != nil {
		_ = sess.close()
	}
}

func writeJSONRPCError(w http.ResponseWriter, statusCode, rpcCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      nil,
		"error": map[string]any{
			"code":    rpcCode,
			"message": message,
		},
	})
}

func idKey(id jsonrpc.ID) string {
	return fmt.Sprintf("%T:%v", id.Raw(), id.Raw())
}

// httpMCPSession 实现 mcp.Transport 与 mcp.Connection，将 HTTP 请求桥接到 mcp.Server。
type httpMCPSession struct {
	id      string
	inCh    chan jsonrpc.Message
	done    chan struct{}
	mu      sync.Mutex
	waiters map[string]chan jsonrpc.Message
	closed  bool
}

func newHTTPMCPSession(id string) *httpMCPSession {
	return &httpMCPSession{
		id:      id,
		inCh:    make(chan jsonrpc.Message, 64),
		done:    make(chan struct{}),
		waiters: make(map[string]chan jsonrpc.Message),
	}
}

func (s *httpMCPSession) Connect(_ context.Context) (mcp.Connection, error) {
	return s, nil
}

func (s *httpMCPSession) SessionID() string {
	return s.id
}

func (s *httpMCPSession) Read(ctx context.Context) (jsonrpc.Message, error) {
	select {
	case msg := <-s.inCh:
		return msg, nil
	case <-s.done:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *httpMCPSession) Write(_ context.Context, msg jsonrpc.Message) error {
	resp, ok := msg.(*jsonrpc.Response)
	if !ok {
		// 服务端主动通知在无 SSE 流模式下静默忽略。
		return nil
	}
	key := idKey(resp.ID)
	s.mu.Lock()
	ch, exists := s.waiters[key]
	if exists {
		delete(s.waiters, key)
	}
	s.mu.Unlock()
	if exists {
		ch <- resp
	}
	return nil
}

func (s *httpMCPSession) Close() error {
	return s.close()
}

func (s *httpMCPSession) close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.done)
	for k, ch := range s.waiters {
		close(ch)
		delete(s.waiters, k)
	}
	s.mu.Unlock()
	return nil
}

func (s *httpMCPSession) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *httpMCPSession) registerWaiter(key string) chan jsonrpc.Message {
	ch := make(chan jsonrpc.Message, 1)
	s.mu.Lock()
	s.waiters[key] = ch
	s.mu.Unlock()
	return ch
}

func (s *httpMCPSession) unregisterWaiter(key string) {
	s.mu.Lock()
	delete(s.waiters, key)
	s.mu.Unlock()
}

func (s *httpMCPSession) enqueue(ctx context.Context, msg jsonrpc.Message) error {
	select {
	case s.inCh <- msg:
		return nil
	case <-s.done:
		return io.EOF
	case <-ctx.Done():
		return ctx.Err()
	}
}
