package cloudapi

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"mfncanvas/bridge/internal/protocol"
)

// LoopbackCallbackResult 表示浏览器重定向回本机 127.0.0.1:<port>/callback 时带回的一次性授权结果。
type LoopbackCallbackResult struct {
	Code    string
	ErrCode string
}

// LoopbackCallbackServer 是仅绑定纯 IP 127.0.0.1 临时端口的一次性 OAuth 回调接收器。
type LoopbackCallbackServer struct {
	callbackURL string
	state       string
	srv         *http.Server
	resultCh    chan LoopbackCallbackResult
	once        sync.Once
	closeOnce   sync.Once
}

// StartLoopbackCallback 在 127.0.0.1 随机非特权端口启动一次性本地 OAuth 回调服务。
func StartLoopbackCallback(ctx context.Context) (*LoopbackCallbackServer, error) {
	state, err := protocol.GenerateOpaqueToken("st_", 24)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("启动本地授权回调端口失败: %w", err)
	}
	addr := ln.Addr().String()
	cb := &LoopbackCallbackServer{
		callbackURL: "http://" + addr + "/callback",
		state:       state,
		resultCh:    make(chan LoopbackCallbackResult, 1),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", cb.handleCallback)
	cb.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = cb.srv.Serve(ln)
	}()
	go func() {
		<-ctx.Done()
		cb.Close()
	}()
	return cb, nil
}

// CallbackURL 返回本机纯 IP 回调完整地址（http://127.0.0.1:<port>/callback）。
func (s *LoopbackCallbackServer) CallbackURL() string { return s.callbackURL }

// State 返回本次授权会话的防 CSRF 随机 state。
func (s *LoopbackCallbackServer) State() string { return s.state }

// ResultCh 返回一次性授权回调结果通道。
func (s *LoopbackCallbackServer) ResultCh() <-chan LoopbackCallbackResult { return s.resultCh }

// Close 优雅关闭本机临时回调端口（幂等可重复调用）。
func (s *LoopbackCallbackServer) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.srv != nil {
			cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = s.srv.Shutdown(cctx)
		}
	})
}

func (s *LoopbackCallbackServer) handleCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	gotState := strings.TrimSpace(q.Get("state"))
	if gotState == "" || subtle.ConstantTimeCompare([]byte(gotState), []byte(s.state)) != 1 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(renderLoopbackHTML(false, "授权校验失败", "回调 state 校验未通过，请回到客户端重新发起连接。")))
		return
	}
	errCode := strings.TrimSpace(q.Get("error"))
	code := strings.TrimSpace(q.Get("code"))
	if errCode != "" {
		s.once.Do(func() {
			s.resultCh <- LoopbackCallbackResult{ErrCode: errCode}
		})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(renderLoopbackHTML(false, "已取消本次授权", "你已拒绝本次设备连接，现在可以安全关闭此标签页。")))
		return
	}
	if code == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(renderLoopbackHTML(false, "缺少授权凭证", "回调未携带有效授权码，请回到客户端重新发起连接。")))
		return
	}
	s.once.Do(func() {
		s.resultCh <- LoopbackCallbackResult{Code: code}
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(renderLoopbackHTML(true, "授权成功，已连接没烦恼 Bridge", "加密通道正在建立中，现在可以安全关闭此标签页并返回客户端。")))
}

func renderLoopbackHTML(ok bool, title, subtitle string) string {
	accent := "#10b981"
	icon := `<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg>`
	if !ok {
		accent = "#71717a"
		icon = `<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>`
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s - 没烦恼 Bridge</title>
<style>
  :root { color-scheme: light dark; }
  body { margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center;
         font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "PingFang SC", sans-serif;
         background: #f7f7f8; color: #09090b; padding: 24px; box-sizing: border-box; }
  @media (prefers-color-scheme: dark) {
    body { background: #09090b; color: #f4f4f5; }
    .card { background: #111114 !important; border-color: rgba(255,255,255,0.08) !important; }
    .sub { color: #a1a1aa !important; }
  }
  .card { width: 100%%; max-width: 420px; background: #fff; border: 1px solid rgba(9,9,11,0.08);
          border-radius: 16px; padding: 32px 28px; text-align: center; box-shadow: 0 2px 12px rgba(9,9,11,0.05); }
  .badge { width: 52px; height: 52px; border-radius: 999px; margin: 0 auto 16px; display: flex;
           align-items: center; justify-content: center; background: %s1a; color: %s; }
  h1 { margin: 0 0 8px; font-size: 18px; font-weight: 600; letter-spacing: -0.01em; }
  .sub { margin: 0; font-size: 13px; line-height: 1.6; color: #52525b; }
</style>
</head>
<body>
  <div class="card">
    <div class="badge">%s</div>
    <h1>%s</h1>
    <p class="sub">%s</p>
  </div>
</body>
</html>`, title, accent, accent, icon, title, subtitle)
}
