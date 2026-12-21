package canvas

import (
	"net/http"
	"testing"
)

func TestCanvasRealtimeOriginAllowed(t *testing.T) {
	same := httptestRequest("https://app.example/canvas", "app.example")
	if !canvasRealtimeOriginAllowed(same) {
		t.Fatal("same origin must be allowed")
	}
	empty := httptestRequest("", "app.example")
	if canvasRealtimeOriginAllowed(empty) {
		t.Fatal("empty origin must be rejected")
	}
	nullOrigin := httptestRequest("null", "app.example")
	if canvasRealtimeOriginAllowed(nullOrigin) {
		t.Fatal("null origin must be rejected")
	}
	cross := httptestRequest("https://evil.example", "app.example")
	if canvasRealtimeOriginAllowed(cross) {
		t.Fatal("cross origin must be rejected")
	}
}

func httptestRequest(origin, host string) *http.Request {
	req, _ := http.NewRequest(http.MethodGet, "https://"+host+"/api/v1/canvas-projects/demo/realtime", nil)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return req
}
