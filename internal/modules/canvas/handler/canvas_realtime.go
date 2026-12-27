package canvas

import (
	"context"
	"encoding/json"
	canvasmod "mfncanvas/internal/modules/canvas"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/observability"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// canvasRealtimeWelcomeMessage / canvasRealtimeHeartbeatMessage 是实时房间下行 DTO，
// 显式字段可避免把内部 map 结构直接泄露为协议契约。
type canvasRealtimeWelcomeMessage struct {
	Type   string                     `json:"type"`
	SelfID string                     `json:"selfId"`
	Peers  []canvasmod.CanvasPresence `json:"peers"`
}

type canvasRealtimeHeartbeatMessage struct {
	Type string `json:"type"`
}

// newCanvasRealtimeUpgrader 构造 WebSocket 升级器；同源校验与缓冲区配置集中在构造函数中。
func newCanvasRealtimeUpgrader() *websocket.Upgrader {
	return &websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     canvasRealtimeOriginAllowed,
	}
}

// canvasRealtimeOriginAllowed 严格按 scheme + host（含端口归一化）校验同源：
// 拒绝空 Origin、null、非 http(s) 协议、带凭据 Origin、跨主机及 http/https 降级跨协议，避免跨站 WebSocket 劫持。
func canvasRealtimeOriginAllowed(r *http.Request) bool {
	if r == nil {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || strings.EqualFold(origin, "null") {
		return false
	}
	originScheme, originHost, ok := canonicalOriginSchemeHost(origin)
	if !ok {
		return false
	}
	reqScheme, reqHost, ok := expectedCanvasRealtimeSchemeHost(r)
	if !ok {
		return false
	}
	return originScheme == reqScheme && originHost == reqHost
}

func canonicalOriginSchemeHost(raw string) (string, string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.User != nil || parsed.Hostname() == "" {
		return "", "", false
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", "", false
	}
	host := canonicalHostPort(scheme, parsed.Host)
	if host == "" {
		return "", "", false
	}
	return scheme, host, true
}

func expectedCanvasRealtimeSchemeHost(r *http.Request) (string, string, bool) {
	rawHost := strings.TrimSpace(r.Host)
	if rawHost == "" {
		return "", "", false
	}
	scheme := "http"
	switch {
	case r.TLS != nil:
		scheme = "https"
	case r.URL != nil && (strings.EqualFold(r.URL.Scheme, "https") || strings.EqualFold(r.URL.Scheme, "wss")):
		scheme = "https"
	case httpx.IsTrustedProxyRemoteAddr(r.RemoteAddr) && isForwardedHTTPS(r.Header.Get("X-Forwarded-Proto")):
		scheme = "https"
	default:
		// 反向代理 TLS 终结且未透传 X-Forwarded-Proto 时，若 PublicBaseURL 同主机声明为 https，仍禁止明文 http Origin 降级。
		if baseScheme, baseHost, ok := canonicalOriginSchemeHost(config.Cfg.PublicBaseURL); ok && baseScheme == "https" {
			if canonicalHostPort("https", rawHost) == baseHost {
				scheme = "https"
			}
		}
	}
	host := canonicalHostPort(scheme, rawHost)
	if host == "" {
		return "", "", false
	}
	return scheme, host, true
}

func isForwardedHTTPS(header string) bool {
	if header == "" {
		return false
	}
	first := strings.TrimSpace(strings.Split(header, ",")[0])
	return strings.EqualFold(first, "https") || strings.EqualFold(first, "wss")
}

func canonicalHostPort(scheme, rawHost string) string {
	rawHost = strings.TrimSpace(rawHost)
	if rawHost == "" || strings.ContainsAny(rawHost, " /\\@?#") {
		return ""
	}
	host := rawHost
	port := ""
	if parsedHost, parsedPort, err := net.SplitHostPort(rawHost); err == nil {
		host, port = parsedHost, parsedPort
	} else {
		host = strings.TrimSuffix(strings.TrimPrefix(rawHost, "["), "]")
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return ""
	}
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return host + ":" + port
	}
	return host
}

func (endpoints Handler) CanvasProjectRealtime(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := endpoints.CanvasRealtimeUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	session, peers, err := endpoints.CanvasRealtimeUseCases.OpenCanvasRealtime(ctx, ownerKey, canvasID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	doneHandler := session.TrackHandler()
	if doneHandler == nil {
		session.Close()
		httpx.FailError(w, context.Canceled)
		return
	}
	// defer 顺序：先关 conn 并等读泵退出 → 再 session.Close() → 最后通知 RealtimeHub.Close 本 handler 已完全退出。
	defer doneHandler()
	defer session.Close()
	conn, err := newCanvasRealtimeUpgrader().Upgrade(w, r, nil)
	if err != nil {
		return
	}
	readDone := make(chan struct{})
	defer func() {
		// 先关闭连接唤醒阻塞中的 ReadMessage，再等待读泵协程退出，彻底杜绝僵死连接协程泄漏。
		_ = conn.Close()
		<-readDone
	}()
	pongWait := endpoints.realtimePongWait()
	conn.SetReadLimit(32768)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	write := func(value any) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(value)
	}
	if write(canvasRealtimeWelcomeMessage{Type: "welcome", SelfID: session.ID(), Peers: peers}) != nil {
		close(readDone)
		return
	}
	go func() {
		defer close(readDone)
		defer cancel()
		defer observability.RecoverGoroutine("canvas_realtime_reader", nil)
		window, count := time.Now(), 0
		for {
			_, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(pongWait))
			var message struct {
				Type   string                   `json:"type"`
				Cursor *canvasmod.PresencePoint `json:"cursor"`
				Drag   []canvasmod.PresenceNode `json:"drag"`
			}
			if json.Unmarshal(payload, &message) != nil {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "invalid presence message"), time.Now().Add(time.Second))
				return
			}
			if time.Since(window) >= time.Second {
				window, count = time.Now(), 0
			}
			count++
			if count > 80 || message.Type != "presence" || session.Update(message.Cursor, message.Drag) != nil {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "invalid presence message"), time.Now().Add(time.Second))
				return
			}
		}
	}()
	ticker := time.NewTicker(endpoints.realtimeHeartbeatInterval())
	defer ticker.Stop()
	closeSession := func(reason string) {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, reason), time.Now().Add(time.Second))
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-endpoints.ShutdownCh:
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down"), time.Now().Add(time.Second))
			return
		case <-session.Done():
			return
		case event := <-session.Events:
			if event.Peer != nil && event.Peer.ID == session.ID() {
				continue
			}
			if write(event) != nil {
				return
			}
		case <-ticker.C:
			checkCtx, cancelCheck := context.WithTimeout(r.Context(), 3*time.Second)
			revalidateErr := error(nil)
			if endpoints.CanvasRealtimeUseCases.RevalidateSession != nil {
				revalidateErr = endpoints.CanvasRealtimeUseCases.RevalidateSession(checkCtx, r, ownerKey)
			} else if currentOwner, err := endpoints.CanvasRealtimeUseCases.CanvasOwnerKey(checkCtx); err != nil || currentOwner != ownerKey {
				revalidateErr = err
				if revalidateErr == nil {
					revalidateErr = context.Canceled
				}
			}
			cancelCheck()
			if revalidateErr != nil {
				// 会话撤销/账号禁用/校验失败时主动关闭连接，客户端需重新认证。
				closeSession("session expired")
				return
			}
			if err := endpoints.CanvasRealtimeUseCases.CanvasProjectExists(ownerKey, canvasID); err != nil {
				closeSession("canvas unavailable")
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
			if write(canvasRealtimeHeartbeatMessage{Type: "heartbeat"}) != nil {
				return
			}
			if !session.Heartbeat() {
				closeSession("session expired")
				return
			}
		}
	}
}

func (endpoints Handler) realtimeHeartbeatInterval() time.Duration {
	if endpoints.RealtimeHeartbeatInterval > 0 {
		return endpoints.RealtimeHeartbeatInterval
	}
	return 15 * time.Second
}

func (endpoints Handler) realtimePongWait() time.Duration {
	if endpoints.RealtimePongWait > 0 {
		return endpoints.RealtimePongWait
	}
	return 60 * time.Second
}
