package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestOldCanvasProjectRoutesAreGone(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := New()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/canvas/projects/demo/sync-status", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("old canvas route status = %d", rec.Code)
	}
}

func TestRegisterCanvasProjectRoutesOnSecondGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	personal := engine.Group("/api/v1")
	registerCanvasProjectRoutes(personal)
	team := engine.Group("/api/v1/teams/demo/workspace")
	registerCanvasProjectRoutes(team)
	wanted := map[string]bool{
		"GET /api/v1/canvas-projects":                                   false,
		"PATCH /api/v1/canvas-projects/:id/operations":                  false,
		"POST /api/v1/canvas-projects/:id/edit-lease":                   false,
		"GET /api/v1/teams/demo/workspace/canvas-projects":              false,
		"GET /api/v1/teams/demo/workspace/canvas-projects/:id/realtime": false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := wanted[key]; ok {
			wanted[key] = true
		}
	}
	for key, found := range wanted {
		if !found {
			t.Fatalf("missing route %s", key)
		}
	}
}

func TestEngineMountsTeamWorkspaceCanvasRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := New()
	wanted := map[string]bool{
		"GET /api/v1/canvas-projects":                                          false,
		"PATCH /api/v1/canvas-projects/:id/operations":                         false,
		"GET /api/v1/teams/:teamId/workspace/canvas-projects":                  false,
		"PATCH /api/v1/teams/:teamId/workspace/canvas-projects/:id/operations": false,
		"GET /api/v1/teams/:teamId/workspace/canvas-projects/:id/realtime":     false,
		"POST /api/v1/teams/:teamId/workspace/canvas-projects/:id/edit-lease":  false,
		"GET /api/v1/teams/:teamId/workspace/user-data/snapshot":               false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := wanted[key]; ok {
			wanted[key] = true
		}
	}
	for key, found := range wanted {
		if !found {
			t.Fatalf("missing route %s", key)
		}
	}
}
