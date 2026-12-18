package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"mfncanvas/internal/service"
)

var canvasRealtimeUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     canvasRealtimeOriginAllowed,
}

// canvasRealtimeOriginAllowed 同源才升级。空 Origin 视为非浏览器/同源请求。
func canvasRealtimeOriginAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

func CanvasProjectRealtime(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := service.CanvasOwnerKey(r.Context())
	if err != nil {
		FailError(w, err)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	session, peers, err := service.OpenCanvasRealtime(ctx, ownerKey, canvasID)
	if err != nil {
		FailError(w, err)
		return
	}
	defer session.Close()
	conn, err := canvasRealtimeUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(32768)
	write := func(value any) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(value)
	}
	if write(map[string]any{"type": "welcome", "selfId": session.ID(), "peers": peers}) != nil {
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
				Type   string                       `json:"type"`
				Cursor *service.CanvasPresencePoint `json:"cursor"`
				Drag   []service.CanvasPresenceNode `json:"drag"`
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
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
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
			if _, err := service.CanvasOwnerKey(r.Context()); err != nil {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "session expired"), time.Now().Add(time.Second))
				return
			}
			if err := service.CanvasProjectExists(ownerKey, canvasID); err != nil {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "canvas unavailable"), time.Now().Add(time.Second))
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
			if write(map[string]any{"type": "heartbeat"}) != nil {
				return
			}
			session.Heartbeat()
		}
	}
}
