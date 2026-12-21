package canvas

import (
	"context"
	"encoding/json"
	canvasmod "mfncanvas/internal/modules/canvas"
	"mfncanvas/internal/platform/httpx"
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

// canvasRealtimeOriginAllowed 同源才升级：浏览器 Cookie 认证连接必须携带非空同源 Origin，
// 空 Origin、null 或跨源一律拒绝，避免跨站 WebSocket 劫持。
func canvasRealtimeOriginAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || strings.EqualFold(origin, "null") {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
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
	defer session.Close()
	conn, err := newCanvasRealtimeUpgrader().Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(32768)
	write := func(value any) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(value)
	}
	if write(canvasRealtimeWelcomeMessage{Type: "welcome", SelfID: session.ID(), Peers: peers}) != nil {
		return
	}
	go func() {
		defer cancel()
		window, count := time.Now(), 0
		for {
			_, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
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
