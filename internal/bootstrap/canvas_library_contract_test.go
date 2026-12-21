package bootstrap

import (
	"encoding/json"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"testing"
)

func TestCurrentUserCanvasProjectsPageSearchAndGet(t *testing.T) {
	store := openTestStore(t)
	app := newBootstrapTestEnv(t, store)

	ctx := canvasTestContext("user-canvas-library")
	created, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-lib-1", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-lib-1",
		Operations: []document.Operation{{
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
	page, err := testProjectsForEnv(app).CurrentUserCanvasProjectsPage(ctx, 1, 40, "洗衣", "name")
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Projects) != 1 || page.Projects[0].ID != "canvas-lib-1" {
		t.Fatalf("page = %#v", page)
	}
	_, metadata, err := testProjectsForEnv(app).CurrentUserCanvasProject(ctx, "canvas-lib-1")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Revision != created.Revision {
		t.Fatalf("revision = %d", metadata.Revision)
	}
	lease, err := testProjectsForEnv(app).ChangeCanvasEditLease(ctx, "canvas-lib-1", canvassvc.CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-a", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	if lease.Token == "" {
		t.Fatal("expected lease token")
	}
}
