// Package bridge 是进程级单一固定共享端口 Bridge HTTP 服务：
// 复用单个 net.Listener 与 http.Server，通过内存安全路由注册表 + 可选 Redis 共享会话表按高熵 sessionToken 隔离并发 Run，
// 并为每条会话永久绑定不可变 RunLeaseFence；多实例 LB 路由命中非发起实例时可回查 Redis 完成常量时间校验并无状态放行；
// 任一回调返回 ErrStaleLease 时仅注销该单条会话并取消其子进程，严禁关闭共享 HTTP Server；
// 仅使用显式 DTO 编解码，不包含数据库或业务规则，不挂载公开 /api/v1 路由。
package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/httpx"
	platformredis "mfncanvas/internal/platform/redis"
)

const (
	bridgeRunsPrefix      = "/bridge/runs/"
	bridgeSessionRedisTTL = 10 * time.Minute
	bridgeRedisOpTimeout  = 2 * time.Second
)

// deleteBridgeSessionIfTokenMatches 仅在 Redis 会话的 tokenSha256 与当前注销会话一致时删除，
// 防止租约切换后旧代次实例延迟注销误删新接管实例刚刚写入的 Bridge 会话。
var deleteBridgeSessionIfTokenMatches = redis.NewScript(`
local cur = redis.call('GET', KEYS[1])
if cur and string.find(cur, ARGV[1], 1, true) then
	return redis.call('DEL', KEYS[1])
end
return 0
`)

type redisBridgeSessionRecord struct {
	TokenSHA256     string                 `json:"tokenSha256"`
	Fence           agentdto.RunLeaseFence `json:"fence"`
	OwnerInstanceID string                 `json:"ownerInstanceId"`
}

type bridgeSession struct {
	runID       string
	fence       agentdto.RunLeaseFence
	token       string
	tokenSHA256 string
	handler     application.BridgeHandler
	cancelOnce  sync.Once
	cancel      func()
}

func (s *bridgeSession) triggerCancel() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancelOnce.Do(s.cancel)
}

func sha256Hex(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func bridgeSessionRedisKey(runID string) string {
	return platformredis.Key("agent", "bridge", "session", runID)
}

// Server 是进程级共享 Bridge HTTP 服务，同时实现 application.BridgePort 与 application.BridgeCloser。
type Server struct {
	mu            sync.RWMutex
	handler       application.BridgeHandler
	redis         *redis.Client
	listenAddr    string
	advertiseHost string
	listener      net.Listener
	http          *http.Server
	serveDone     chan struct{}
	startedAt     time.Time
	closed        bool
	sessions      map[string]*bridgeSession
}

var (
	_ application.BridgePort   = (*Server)(nil)
	_ application.BridgeCloser = (*Server)(nil)
)

// New 创建监听本地 127.0.0.1:0（进程级仅分配 1 个端口复用）的共享 Bridge 服务。
func New(handler application.BridgeHandler) (*Server, error) {
	return NewWithAddr(handler, "127.0.0.1:0", "127.0.0.1")
}

// NewWithAddr 创建指定监听地址与回调主机名的进程级共享 Bridge 服务。
// 生产对接独立 agent-runner 容器时监听 AGENT_BRIDGE_LISTEN_ADDR（如 0.0.0.0:18081）
// 并以 AGENT_BRIDGE_HOST（如 app）作为回调主机名；开发默认 127.0.0.1:0 进程级复用单端口。
func NewWithAddr(handler application.BridgeHandler, listenAddr, advertiseHost string) (*Server, error) {
	listenAddr = strings.TrimSpace(listenAddr)
	if listenAddr == "" {
		listenAddr = "127.0.0.1:0"
	}
	advertiseHost = strings.TrimSpace(advertiseHost)
	return &Server{
		handler:       handler,
		listenAddr:    listenAddr,
		advertiseHost: advertiseHost,
		sessions:      make(map[string]*bridgeSession),
	}, nil
}

// SetRedisClient 注入多实例共享 Redis 客户端，启用 Bridge 会话跨实例无状态鉴权与续期；
// 保持 NewWithAddr 签名不变，便于装配层按需一行接线。
func (s *Server) SetRedisClient(client *redis.Client) *Server {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.redis = client
	s.mu.Unlock()
	return s
}

// WithRedis 链式注入多实例共享 Redis 客户端（与 SetRedisClient 等价）。
func (s *Server) WithRedis(client *redis.Client) *Server {
	return s.SetRedisClient(client)
}

// SetHandler 设置共享默认 BridgeHandler，用于多实例 LB 路由命中 Redis 会话但本机内存未注册时的无状态回调处理。
func (s *Server) SetHandler(handler application.BridgeHandler) *Server {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.handler = handler
	s.mu.Unlock()
	return s
}

// Start 幂等启动单一固定共享端口监听；同一进程生命周期内仅创建 1 个 net.Listener。
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startLocked()
}

func (s *Server) startLocked() error {
	if s.closed {
		return errors.New("共享 Bridge 服务已关闭")
	}
	if s.listener != nil {
		return nil
	}
	listener, err := net.Listen("tcp", s.listenAddr)
	if err != nil {
		return err
	}
	s.listener = listener
	s.startedAt = time.Now()
	mux := http.NewServeMux()
	mux.HandleFunc(bridgeRunsPrefix, s.serveBridge)
	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		// 模型步/工具调用超时由 Run 与步骤上下文控制，这里仅设宽松传输兜底。
		ReadTimeout:  30 * time.Minute,
		WriteTimeout: 30 * time.Minute,
	}
	serveDone := make(chan struct{})
	s.serveDone = serveDone
	srv := s.http
	addr := listener.Addr().String()
	go func() {
		defer close(serveDone)
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.Default().Error("agent bridge http server panicked", "addr", addr, "panic", recovered, "stack", string(debug.Stack()))
			}
		}()
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Default().Error("agent bridge http server stopped unexpectedly", "addr", addr, "err", err)
		}
	}()
	return nil
}

// URL 返回共享 Bridge 服务基址（http://<host>:<port>）。
func (s *Server) URL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.baseURLLocked()
}

func (s *Server) baseURLLocked() string {
	if s.listener == nil {
		return ""
	}
	addr := s.listener.Addr().String()
	if s.advertiseHost != "" {
		if _, port, err := net.SplitHostPort(addr); err == nil && port != "" {
			return "http://" + net.JoinHostPort(s.advertiseHost, port)
		}
	}
	return "http://" + addr
}

// RegisterRun 向进程级共享 Bridge 注册单 Run 会话，绑定不可变 RunLeaseFence 与单会话 cancel 回调；
// 返回独立高熵 sessionToken 与固定前缀 URL：http://<host>:<port>/bridge/runs/{runID}。
func (s *Server) RegisterRun(fence agentdto.RunLeaseFence, cancel func()) (token, bridgeURL string, err error) {
	s.mu.RLock()
	handler := s.handler
	s.mu.RUnlock()
	return s.RegisterRunWithHandler(fence, handler, cancel)
}

// RegisterRunWithHandler 注册单 Run 会话并允许指定该会话对应的 BridgeHandler（用于延迟绑定场景）。
// 若配置了 Redis，同步写入 mfncanvas:agent:bridge:session:<runID>（仅存 tokenSHA256、fence、ownerInstanceId，TTL 10 分钟），
// 保障多实例 LB 路由时任意实例均可无状态鉴权与放行。
func (s *Server) RegisterRunWithHandler(fence agentdto.RunLeaseFence, handler application.BridgeHandler, cancel func()) (token, bridgeURL string, err error) {
	fence.RunID = strings.TrimSpace(fence.RunID)
	fence.LeaseOwner = strings.TrimSpace(fence.LeaseOwner)
	if !fence.Valid() {
		return "", "", errors.New("RunLeaseFence 无效：runId、leaseOwner 与 leaseEpoch 必填")
	}
	if strings.Contains(fence.RunID, "/") {
		return "", "", errors.New("runId 不能包含路径分隔符")
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(tokenBytes)
	tokenHash := sha256Hex(token)

	s.mu.Lock()
	if handler == nil {
		handler = s.handler
	}
	if handler == nil {
		s.mu.Unlock()
		return "", "", errors.New("BridgeHandler 未配置")
	}
	if err := s.startLocked(); err != nil {
		s.mu.Unlock()
		return "", "", err
	}
	redisClient := s.redis
	bridgeURL = s.baseURLLocked() + bridgeRunsPrefix + url.PathEscape(fence.RunID)
	s.mu.Unlock()

	if redisClient != nil {
		if err := writeRedisBridgeSession(redisClient, fence, tokenHash); err != nil {
			return "", "", err
		}
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		if redisClient != nil {
			deleteRedisBridgeSession(redisClient, fence.RunID, tokenHash)
		}
		return "", "", errors.New("共享 Bridge 服务已关闭")
	}
	if s.handler == nil {
		s.handler = handler
	}
	s.sessions[token] = &bridgeSession{
		runID:       fence.RunID,
		fence:       fence,
		token:       token,
		tokenSHA256: tokenHash,
		handler:     handler,
		cancel:      cancel,
	}
	s.mu.Unlock()
	return token, bridgeURL, nil
}

func writeRedisBridgeSession(client *redis.Client, fence agentdto.RunLeaseFence, tokenHash string) error {
	payload, err := json.Marshal(redisBridgeSessionRecord{
		TokenSHA256:     tokenHash,
		Fence:           fence,
		OwnerInstanceID: fence.LeaseOwner,
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeRedisOpTimeout)
	defer cancel()
	return client.Set(ctx, bridgeSessionRedisKey(fence.RunID), payload, bridgeSessionRedisTTL).Err()
}

func deleteRedisBridgeSession(client *redis.Client, runID, tokenHash string) {
	if client == nil || strings.TrimSpace(runID) == "" || tokenHash == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeRedisOpTimeout)
	defer cancel()
	marker := `"tokenSha256":"` + tokenHash + `"`
	if err := deleteBridgeSessionIfTokenMatches.Run(ctx, client, []string{bridgeSessionRedisKey(runID)}, marker).Err(); err != nil && !errors.Is(err, redis.Nil) {
		slog.Default().Warn("delete agent bridge redis session failed", "run_id", runID, "err", err)
	}
}

// RenewRunSession 为指定 Run 在 Redis 中的 Bridge 会话续期 10 分钟（随租约心跳或桥接回调调用）；
// 当 Redis 重启导致 key 丢失（Expire 返回 false）且本机 sessions 中该 runID 仍活跃时，自动 Set 重建 Redis key。
func (s *Server) RenewRunSession(ctx context.Context, runID string) error {
	if s == nil {
		return nil
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil
	}
	s.mu.RLock()
	client := s.redis
	var activeSess *bridgeSession
	for _, sess := range s.sessions {
		if sess != nil && sess.runID == runID {
			if activeSess == nil || sess.fence.LeaseEpoch >= activeSess.fence.LeaseEpoch {
				activeSess = sess
			}
		}
	}
	s.mu.RUnlock()
	if client == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opCtx, cancel := context.WithTimeout(ctx, bridgeRedisOpTimeout)
	renewed, err := client.Expire(opCtx, bridgeSessionRedisKey(runID), bridgeSessionRedisTTL).Result()
	cancel()
	if err != nil {
		return err
	}
	if !renewed && activeSess != nil {
		return writeRedisBridgeSession(client, activeSess.fence, activeSess.tokenSHA256)
	}
	return nil
}

func (s *Server) touchRedisSession(ctx context.Context, runID string) {
	if err := s.RenewRunSession(ctx, runID); err != nil {
		slog.Default().Warn("renew agent bridge redis session ttl failed", "run_id", runID, "err", err)
	}
}

// UnregisterRun 从路由注册表移除指定 sessionToken，并在配置 Redis 时条件清理共享会话，
// 不影响其他并发 Run 或共享 HTTP Server。
func (s *Server) UnregisterRun(token string) {
	if token == "" {
		return
	}
	s.mu.Lock()
	sess := s.sessions[token]
	delete(s.sessions, token)
	client := s.redis
	s.mu.Unlock()
	if sess != nil && client != nil {
		deleteRedisBridgeSession(client, sess.runID, sess.tokenSHA256)
	}
}

// ActiveSessionCount 返回当前已注册的活跃 Bridge 会话数量。
func (s *Server) ActiveSessionCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.sessions)
}

// Open 实现 application.BridgePort：向单一共享 Bridge Server 注册单 Run 会话。
func (s *Server) Open(_ context.Context, fence agentdto.RunLeaseFence, handler application.BridgeHandler, cancel func()) (application.BridgeSession, error) {
	token, bridgeURL, err := s.RegisterRunWithHandler(fence, handler, cancel)
	if err != nil {
		return application.BridgeSession{}, err
	}
	return application.BridgeSession{
		URL:   bridgeURL,
		Token: token,
		Close: func() { s.UnregisterRun(token) },
	}, nil
}

// Close 仅在服务优雅关停时调用：注销全部剩余会话、触发其 cancel、关闭共享 HTTP Server 并等待 Serve 协程退出。
func (s *Server) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		serveDone := s.serveDone
		s.mu.Unlock()
		if serveDone != nil {
			select {
			case <-serveDone:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	s.closed = true
	srv := s.http
	serveDone := s.serveDone
	client := s.redis
	remaining := make([]*bridgeSession, 0, len(s.sessions))
	for token, sess := range s.sessions {
		remaining = append(remaining, sess)
		delete(s.sessions, token)
	}
	s.mu.Unlock()

	for _, sess := range remaining {
		if client != nil {
			deleteRedisBridgeSession(client, sess.runID, sess.tokenSHA256)
		}
		sess.triggerCancel()
	}
	if srv == nil {
		return nil
	}
	err := srv.Shutdown(ctx)
	if err != nil {
		// 优雅排空超时或取消时强制关闭底层连接，确保 Serve 协程必定退出。
		_ = srv.Close()
	}
	if serveDone != nil {
		select {
		case <-serveDone:
		case <-ctx.Done():
			if err == nil {
				err = ctx.Err()
			}
		}
	}
	return err
}

// authenticateSession 对全部本机已注册会话执行常量时间 Bearer Token 比对（不早退），防止时序侧信道。
func (s *Server) authenticateSession(provided string) (*bridgeSession, bool) {
	if provided == "" {
		return nil, false
	}
	providedBytes := []byte(provided)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var matched *bridgeSession
	for _, sess := range s.sessions {
		if subtle.ConstantTimeCompare(providedBytes, []byte(sess.token)) == 1 {
			matched = sess
		}
	}
	return matched, matched != nil
}

// authenticateRedisSession 在本机内存未命中时回查 Redis 共享会话记录：
// 使用常量时间比较 sha256(token) 与存储的 tokenSha256，校验通过后用全局无状态 handler + 还原出的 fence 构建临时会话。
func (s *Server) authenticateRedisSession(ctx context.Context, pathRunID, provided string) (*bridgeSession, int, agentdto.BridgeErrorResponse, bool) {
	s.mu.RLock()
	client := s.redis
	handler := s.handler
	s.mu.RUnlock()
	if client == nil || provided == "" || pathRunID == "" {
		return nil, http.StatusUnauthorized, agentdto.BridgeErrorResponse{Code: "unauthorized", Message: "Bearer 鉴权失败"}, false
	}
	lookupCtx, cancel := context.WithTimeout(ctx, bridgeRedisOpTimeout)
	raw, err := client.Get(lookupCtx, bridgeSessionRedisKey(pathRunID)).Result()
	cancel()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			slog.Default().Warn("lookup agent bridge redis session failed", "run_id", pathRunID, "err", err)
		}
		return nil, http.StatusUnauthorized, agentdto.BridgeErrorResponse{Code: "unauthorized", Message: "Bearer 鉴权失败"}, false
	}
	var rec redisBridgeSessionRecord
	if json.Unmarshal([]byte(raw), &rec) != nil || rec.TokenSHA256 == "" || !rec.Fence.Valid() {
		return nil, http.StatusUnauthorized, agentdto.BridgeErrorResponse{Code: "unauthorized", Message: "Bearer 鉴权失败"}, false
	}
	providedHash := sha256Hex(provided)
	if subtle.ConstantTimeCompare([]byte(providedHash), []byte(rec.TokenSHA256)) != 1 {
		return nil, http.StatusUnauthorized, agentdto.BridgeErrorResponse{Code: "unauthorized", Message: "Bearer 鉴权失败"}, false
	}
	if rec.Fence.RunID != pathRunID {
		return nil, http.StatusForbidden, agentdto.BridgeErrorResponse{Code: "run_mismatch", Message: "Run 不匹配"}, false
	}
	if handler == nil {
		slog.Default().Error("agent bridge stateless redis hit without default handler", "run_id", pathRunID)
		return nil, http.StatusInternalServerError, agentdto.BridgeErrorResponse{Code: "bridge_error", Message: "Bridge 内部处理失败"}, false
	}
	return &bridgeSession{
		runID:       rec.Fence.RunID,
		fence:       rec.Fence,
		tokenSHA256: rec.TokenSHA256,
		handler:     handler,
	}, http.StatusOK, agentdto.BridgeErrorResponse{}, true
}

func parseBridgeRunPath(path string) (runID, endpoint string, ok bool) {
	if !strings.HasPrefix(path, bridgeRunsPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(path, bridgeRunsPrefix)
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	decodedRunID, err := url.PathUnescape(parts[0])
	if err != nil || decodedRunID == "" {
		return "", "", false
	}
	switch parts[1] {
	case "model", "tool", "tool-validation", "event":
		return decodedRunID, parts[1], true
	default:
		return "", "", false
	}
}

func (s *Server) serveBridge(w http.ResponseWriter, r *http.Request) {
	pathRunID, endpoint, ok := parseBridgeRunPath(r.URL.Path)
	if !ok {
		writeBridgeJSON(w, http.StatusNotFound, agentdto.BridgeErrorResponse{Code: "not_found", Message: "Bridge 端点不存在"})
		return
	}
	if r.Method != http.MethodPost {
		writeBridgeJSON(w, http.StatusMethodNotAllowed, agentdto.BridgeErrorResponse{Code: "method_not_allowed", Message: "方法不允许"})
		return
	}
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(authorization, prefix) {
		writeBridgeJSON(w, http.StatusUnauthorized, agentdto.BridgeErrorResponse{Code: "unauthorized", Message: "缺少 Bearer 鉴权"})
		return
	}
	provided := strings.TrimSpace(strings.TrimPrefix(authorization, prefix))
	sess, authed := s.authenticateSession(provided)
	if authed && sess != nil {
		if pathRunID != sess.runID {
			writeBridgeJSON(w, http.StatusForbidden, agentdto.BridgeErrorResponse{Code: "run_mismatch", Message: "Run 不匹配"})
			return
		}
	} else {
		var errStatus int
		var errResp agentdto.BridgeErrorResponse
		sess, errStatus, errResp, authed = s.authenticateRedisSession(r.Context(), pathRunID, provided)
		if !authed || sess == nil {
			writeBridgeJSON(w, errStatus, errResp)
			return
		}
	}
	// 每次桥接回调成功鉴权后刷新 Redis 会话 TTL，保证长耗时 Run 多实例持续路由不断链；
	// 若 Redis 重启丢 key 且本机仍持有活跃会话，同步自动重建。
	s.touchRedisSession(r.Context(), sess.runID)

	switch endpoint {
	case "model":
		var req agentdto.BridgeModelRequest
		if !decodeBridgeJSON(w, r, &req, 8<<20) {
			return
		}
		if req.RunID == "" {
			req.RunID = sess.runID
		}
		if req.RunID != sess.runID {
			writeBridgeJSON(w, http.StatusForbidden, agentdto.BridgeErrorResponse{Code: "run_mismatch", Message: "Run 不匹配"})
			return
		}
		resp, err := sess.handler.HandleModel(r.Context(), sess.fence, req)
		if err != nil {
			s.handleCallbackError(w, sess, err)
			return
		}
		writeBridgeJSON(w, http.StatusOK, resp)
	case "tool":
		var req agentdto.BridgeToolRequest
		if !decodeBridgeJSON(w, r, &req, 2<<20) {
			return
		}
		if req.RunID == "" {
			req.RunID = sess.runID
		}
		if req.RunID != sess.runID {
			writeBridgeJSON(w, http.StatusForbidden, agentdto.BridgeErrorResponse{Code: "run_mismatch", Message: "Run 不匹配"})
			return
		}
		resp, err := sess.handler.HandleTool(r.Context(), sess.fence, req)
		if err != nil {
			s.handleCallbackError(w, sess, err)
			return
		}
		writeBridgeJSON(w, http.StatusOK, resp)
	case "tool-validation":
		var req agentdto.BridgeToolValidationRequest
		if !decodeBridgeJSON(w, r, &req, 2<<20) {
			return
		}
		if req.RunID == "" {
			req.RunID = sess.runID
		}
		if req.RunID != sess.runID {
			writeBridgeJSON(w, http.StatusForbidden, agentdto.BridgeErrorResponse{Code: "run_mismatch", Message: "Run 不匹配"})
			return
		}
		resp, err := sess.handler.HandleToolValidation(r.Context(), sess.fence, req)
		if err != nil {
			s.handleCallbackError(w, sess, err)
			return
		}
		writeBridgeJSON(w, http.StatusOK, resp)
	case "event":
		var req agentdto.BridgeEventRequest
		if !decodeBridgeJSON(w, r, &req, 8<<20) {
			return
		}
		if req.RunID == "" {
			req.RunID = sess.runID
		}
		if req.RunID != sess.runID {
			writeBridgeJSON(w, http.StatusForbidden, agentdto.BridgeErrorResponse{Code: "run_mismatch", Message: "Run 不匹配"})
			return
		}
		if err := sess.handler.HandleEvent(r.Context(), sess.fence, req); err != nil {
			s.handleCallbackError(w, sess, err)
			return
		}
		writeBridgeJSON(w, http.StatusOK, agentdto.BridgeOKResponse{OK: true})
	}
}

type bridgeDecodeRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *bridgeDecodeRecorder) Header() http.Header {
	if r.header == nil {
		r.header = make(http.Header)
	}
	return r.header
}

func (r *bridgeDecodeRecorder) WriteHeader(statusCode int) {
	r.status = statusCode
}

func (r *bridgeDecodeRecorder) Write(p []byte) (int, error) {
	return r.body.Write(p)
}

// decodeBridgeJSON 复用 httpx.DecodeJSONWithLimit 做严格反序列化与体积上限校验，
// 失败时将平台错误信封统一转换为 Bridge 协议的 BridgeErrorResponse{code, message}。
func decodeBridgeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	rec := &bridgeDecodeRecorder{}
	if err := httpx.DecodeJSONWithLimit(rec, r, dst, maxBytes); err != nil {
		status := rec.status
		if status < 400 {
			status = http.StatusBadRequest
		}
		message := "请求体格式无效"
		var envelope struct {
			Msg string `json:"msg"`
		}
		if json.Unmarshal(rec.body.Bytes(), &envelope) == nil && strings.TrimSpace(envelope.Msg) != "" {
			message = strings.TrimSpace(envelope.Msg)
		}
		writeBridgeJSON(w, status, agentdto.BridgeErrorResponse{Code: "invalid_request", Message: message})
		return false
	}
	return true
}

func (s *Server) revokeSession(sess *bridgeSession) {
	if sess == nil {
		return
	}
	if sess.token != "" {
		s.UnregisterRun(sess.token)
		return
	}
	s.mu.RLock()
	client := s.redis
	s.mu.RUnlock()
	if client != nil {
		deleteRedisBridgeSession(client, sess.runID, sess.tokenSHA256)
	}
}

// handleCallbackError 严格执行防退化红线 #5：
// 收到 ErrStaleLease 时仅注销该单条 sessionToken 并调用该会话的 cancel() 停对应子进程，严禁关闭共享 HTTP Server；
// 内部错误细节仅写入服务端日志，对外只返回安全脱敏文案。
func (s *Server) handleCallbackError(w http.ResponseWriter, sess *bridgeSession, err error) {
	if errors.Is(err, application.ErrStaleLease) {
		s.revokeSession(sess)
		sess.triggerCancel()
		writeBridgeJSON(w, http.StatusConflict, agentdto.BridgeErrorResponse{Code: "stale_lease", Message: "Run 租约已失效"})
		return
	}
	if errors.Is(err, application.ErrRunClosed) {
		s.revokeSession(sess)
		writeBridgeJSON(w, http.StatusConflict, agentdto.BridgeErrorResponse{Code: "run_closed", Message: "Run 已结束"})
		return
	}
	slog.Default().Error("agent bridge callback failed", "run_id", sess.runID, "err", err)
	writeBridgeJSON(w, http.StatusInternalServerError, agentdto.BridgeErrorResponse{Code: "bridge_error", Message: "Bridge 内部处理失败"})
}

func writeBridgeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
