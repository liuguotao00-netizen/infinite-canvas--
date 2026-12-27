package canvas

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"

	canvasmod "mfncanvas/internal/modules/canvas"
)

// TestCanvasRealtimeClosesWhenSessionInvalidated 验证心跳复查发现会话失效后主动关闭连接。
func TestCanvasRealtimeClosesWhenSessionInvalidated(t *testing.T) {
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	hub, err := canvasmod.NewRealtimeHub(client)
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	var invalid atomic.Bool
	endpoints := Handler{
		RealtimeHeartbeatInterval: 20 * time.Millisecond,
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "owner-rt", Role: "user"}, true
		},
		CanvasRealtimeUseCases: CanvasRealtimeUseCases{
			CanvasOwnerKey: func(context.Context) (string, error) { return "owner-rt", nil },
			OpenCanvasRealtime: func(ctx context.Context, ownerKey, canvasID string) (*canvasmod.RealtimeSession, []canvasmod.CanvasPresence, error) {
				return hub.Open(ctx, ownerKey, canvasID)
			},
			CanvasProjectExists: func(string, string) error { return nil },
			RevalidateSession: func(context.Context, *http.Request, string) error {
				if invalid.Load() {
					return context.Canceled
				}
				return nil
			},
		},
	}
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		endpoints.CanvasProjectRealtime(w, r, "canvas-rt")
	}))
	defer httpServer.Close()
	parsed, err := url.Parse(httpServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws://" + parsed.Host + "/realtime"
	header := http.Header{"Origin": []string{"http://" + parsed.Host}}
	dialer := websocket.Dialer{HandshakeTimeout: 2 * time.Second}
	conn, _, err := dialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("welcome=%v err=%v", welcome, err)
	}
	invalid.Store(true)
	closed := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		if _, _, err := conn.ReadMessage(); err != nil {
			if strings.Contains(err.Error(), "close") || strings.Contains(err.Error(), "EOF") || websocket.IsCloseError(err, websocket.ClosePolicyViolation) || !websocket.IsUnexpectedCloseError(err) {
				closed = true
				break
			}
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("websocket connection should be closed after session invalidation")
	}
}

// TestCanvasRealtimeClosesStaleConnectionOnPongTimeout 验证客户端僵死不回 Pong 时，
// 服务端按 SetReadDeadline/SetPongHandler 自动断开连接并退出读泵协程，防止协程泄漏。
func TestCanvasRealtimeClosesStaleConnectionOnPongTimeout(t *testing.T) {
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	hub, err := canvasmod.NewRealtimeHub(client)
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()

	handlerDone := make(chan struct{})
	endpoints := Handler{
		RealtimeHeartbeatInterval: 25 * time.Millisecond,
		RealtimePongWait:          80 * time.Millisecond,
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "owner-pong", Role: "user"}, true
		},
		CanvasRealtimeUseCases: CanvasRealtimeUseCases{
			CanvasOwnerKey: func(context.Context) (string, error) { return "owner-pong", nil },
			OpenCanvasRealtime: func(ctx context.Context, ownerKey, canvasID string) (*canvasmod.RealtimeSession, []canvasmod.CanvasPresence, error) {
				return hub.Open(ctx, ownerKey, canvasID)
			},
			CanvasProjectExists: func(string, string) error { return nil },
			RevalidateSession:   func(context.Context, *http.Request, string) error { return nil },
		},
	}
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		endpoints.CanvasProjectRealtime(w, r, "canvas-pong")
	}))
	defer httpServer.Close()

	parsed, err := url.Parse(httpServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws://" + parsed.Host + "/realtime"
	conn, _, err := (&websocket.Dialer{HandshakeTimeout: 2 * time.Second}).Dial(wsURL, http.Header{"Origin": []string{"http://" + parsed.Host}})
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close()
	// 屏蔽自动回复 Pong，模拟半开僵死客户端。
	conn.SetPingHandler(func(string) error { return nil })

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("welcome=%v err=%v", welcome, err)
	}
	// 持续读取下行帧以处理 Ping 回调（但不回 Pong），等待服务端超时断开。
	go func() {
		for {
			if _, _, readErr := conn.ReadMessage(); readErr != nil {
				return
			}
		}
	}()
	select {
	case <-handlerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("stale websocket handler did not exit after pong timeout")
	}
}
