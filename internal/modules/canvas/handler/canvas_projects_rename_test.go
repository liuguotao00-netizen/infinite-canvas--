package canvas

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRenameCanvasProjectHandlerReturnsProjectEnvelope(t *testing.T) {
	endpoints, _ := newCanvasHandlerWithRedis(t, "rename")
	called := false
	endpoints.CanvasProjectsUseCases.RenameCanvasProject = func(ctx context.Context, canvasID string, title string) (json.RawMessage, error) {
		called = true
		if canvasID != "canvas-1" || title != "新名称" {
			t.Fatalf("canvas=%q title=%q", canvasID, title)
		}
		return json.RawMessage(`{"id":"canvas-1","title":"新名称","revision":3}`), nil
	}
	request := httptest.NewRequest(http.MethodPatch, "/api/v1/canvas-projects/canvas-1", strings.NewReader(`{"title":"新名称"}`))
	recorder := httptest.NewRecorder()
	endpoints.RenameCanvasProject(recorder, request, "canvas-1")
	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
	var body struct {
		Data struct {
			Project map[string]any `json:"project"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Project["title"] != "新名称" {
		t.Fatalf("body=%s", recorder.Body.String())
	}
}

func TestRenameCanvasProjectHandlerRejectsUnknownField(t *testing.T) {
	endpoints, _ := newCanvasHandlerWithRedis(t, "rename-unknown")
	request := httptest.NewRequest(http.MethodPatch, "/api/v1/canvas-projects/canvas-1", strings.NewReader(`{"title":"新名称","extra":true}`))
	recorder := httptest.NewRecorder()
	endpoints.RenameCanvasProject(recorder, request, "canvas-1")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
