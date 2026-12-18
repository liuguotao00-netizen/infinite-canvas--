package service

import (
	"encoding/json"
	"testing"

	"mfncanvas/internal/repository"
)

func TestCurrentUserCanvasProjectsPageSearchAndGet(t *testing.T) {
	if _, err := repository.DB(); err != nil {
		t.Fatal(err)
	}
	ctx := canvasTestContext("user-canvas-library")
	created, err := ApplyCanvasOperations(ctx, "canvas-lib-1", CanvasOperationsRequest{
		MutationID: "mut-lib-1",
		Operations: []CanvasOperation{{
			Type: "create_canvas",
			ID:   "canvas-lib-1",
			Patch: map[string]json.RawMessage{
				"title": json.RawMessage(`"洗衣粉画布"`),
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := CurrentUserCanvasProjectsPage(ctx, 1, 40, "洗衣", "name")
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Projects) != 1 || page.Projects[0].ID != "canvas-lib-1" {
		t.Fatalf("page = %#v", page)
	}
	_, metadata, err := CurrentUserCanvasProject(ctx, "canvas-lib-1")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Revision != created.Revision {
		t.Fatalf("revision = %d", metadata.Revision)
	}
	lease, err := ChangeCanvasEditLease(ctx, "canvas-lib-1", CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-a", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	if lease.Token == "" {
		t.Fatal("expected lease token")
	}
}
