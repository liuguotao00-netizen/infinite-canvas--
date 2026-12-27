package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"gorm.io/gorm"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
)

func TestRenameCanvasProjectKeepsOwnerLeaseRevisionAndProjection(t *testing.T) {
	store := openTestStore(t)
	app := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(app)

	ctx := canvasTestContext("user-canvas-rename")
	created, err := projects.ApplyCanvasOperations(ctx, "canvas-rename-1", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-rename-create",
		Operations: []document.Operation{{
			Type:  "create_canvas",
			ID:    "canvas-rename-1",
			Patch: map[string]json.RawMessage{"title": json.RawMessage(`"旧标题"`)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := projects.ChangeCanvasEditLease(ctx, "canvas-rename-1", canvassvc.CanvasEditLeaseRequest{
		NodeID: "node-rename", SessionID: "session-rename", Action: "acquire",
	})
	if err != nil {
		t.Fatal(err)
	}

	raw, err := projects.RenameCanvasProject(ctx, "canvas-rename-1", "  新标题  ")
	if err != nil {
		t.Fatal(err)
	}
	var projection map[string]any
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatalf("projection json: %v", err)
	}
	if projection["title"] != "新标题" {
		t.Fatalf("title = %#v", projection["title"])
	}
	if got := int64(projection["revision"].(float64)); got != created.Revision+1 {
		t.Fatalf("revision = %d, want %d", got, created.Revision+1)
	}
	loaded, metadata, err := projects.CurrentUserCanvasProject(ctx, "canvas-rename-1")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Revision != created.Revision+1 || !strings.Contains(string(loaded), `"新标题"`) {
		t.Fatalf("loaded revision=%d projection=%s", metadata.Revision, loaded)
	}

	// 重命名不得清除节点级编辑租约；状态投影只包含节点与会话，不暴露凭证。
	status, err := projects.CanvasSyncStatus(ctx, "canvas-rename-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Leases) != 1 || status.Leases[0].NodeID != "node-rename" || status.Leases[0].SessionID != "session-rename" {
		t.Fatalf("leases after rename = %#v", status.Leases)
	}
	statusJSON, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(statusJSON), `"token"`) || strings.Contains(string(statusJSON), lease.Token) || strings.Contains(string(statusJSON), `"field"`) {
		t.Fatalf("sync-status must not expose lease credentials or field dimension: %s", statusJSON)
	}

	// owner 隔离：其他用户不能重命名或读取该画布。
	other := canvasTestContext("user-canvas-rename-other")
	if _, err := projects.RenameCanvasProject(other, "canvas-rename-1", "越权标题"); err == nil {
		t.Fatal("expected owner isolation error")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
			t.Fatalf("other owner error = %v", err)
		}
	}

	// 空标题和超长标题均返回 400。
	for _, title := range []string{"   ", strings.Repeat("长", 241)} {
		if _, err := projects.RenameCanvasProject(ctx, "canvas-rename-1", title); err == nil {
			t.Fatalf("expected invalid title error for %q", title)
		} else {
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
				t.Fatalf("invalid title error = %v", err)
			}
		}
	}
}

func TestRenameCanvasProjectEnforcesCapacityAdmission(t *testing.T) {
	store := openTestStore(t)
	app := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(app)
	ctx := canvasTestContext("user-canvas-rename-capacity")
	created, err := projects.ApplyCanvasOperations(ctx, "canvas-rename-cap", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-rename-cap-create",
		Operations: []document.Operation{{
			Type: "create_canvas", ID: "canvas-rename-cap",
			Patch: map[string]json.RawMessage{"title": json.RawMessage(`"旧标题"`)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	projects.Limits = func(*gorm.DB) (int64, int64, error) { return 100, 1, nil }
	if _, err := projects.RenameCanvasProject(ctx, "canvas-rename-cap", strings.Repeat("超", 200)); err == nil {
		t.Fatal("rename must be rejected when structured capacity admission fails")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonStructuredDataExceeded {
			t.Fatalf("unexpected rename capacity error: %v", err)
		}
	}
	_, metadata, err := projects.CurrentUserCanvasProject(ctx, "canvas-rename-cap")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Revision != created.Revision {
		t.Fatalf("rejected rename must not advance revision: %d -> %d", created.Revision, metadata.Revision)
	}
}

func TestRenameCanvasProjectConcurrentWritesAdvanceRevisionMonotonically(t *testing.T) {
	store := openTestStore(t)
	app := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(app)
	ctx := canvasTestContext("user-canvas-rename-concurrent")
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-rename-2", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-rename2-create",
		Operations: []document.Operation{{
			Type:  "create_canvas",
			ID:    "canvas-rename-2",
			Patch: map[string]json.RawMessage{"title": json.RawMessage(`"并发画布"`)},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	const writers = 4
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		go func(index int, requestCtx context.Context) {
			title := "并发标题-" + string(rune('a'+index))
			_, err := projects.RenameCanvasProject(requestCtx, "canvas-rename-2", title)
			errs <- err
		}(i, ctx)
	}
	successes := 0
	for i := 0; i < writers; i++ {
		if err := <-errs; err != nil {
			// SQLite 写锁竞争下允许返回可重试的 revision 冲突，但不得出现数据损坏。
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasRevisionConflict {
				t.Fatalf("concurrent rename error = %v", err)
			}
			continue
		}
		successes++
	}
	if successes == 0 {
		t.Fatal("expected at least one rename to succeed")
	}
	_, metadata, err := projects.CurrentUserCanvasProject(ctx, "canvas-rename-2")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Revision != int64(1+successes) {
		t.Fatalf("revision = %d, want %d", metadata.Revision, 1+successes)
	}
}
