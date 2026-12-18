package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func canvasTestContext(userID string) context.Context {
	return WithUser(context.Background(), model.AuthUser{ID: userID, Username: userID, Role: model.UserRoleUser})
}

func TestCanvasOwnerKeyPersonalEqualsUserID(t *testing.T) {
	ctx := canvasTestContext("user-owner-1")
	got, err := CanvasOwnerKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got != "user-owner-1" {
		t.Fatalf("ownerKey = %q", got)
	}
	if model.TeamContentKey("team-abc") != "t:team-abc" {
		t.Fatal(model.TeamContentKey("team-abc"))
	}
	if id, ok := model.TeamIDFromContentKey("t:team-abc"); !ok || id != "team-abc" {
		t.Fatalf("team id = %q ok=%v", id, ok)
	}
}

func TestApplyCanvasOperationsDigestAndLease(t *testing.T) {
	if _, err := repository.DB(); err != nil {
		t.Fatal(err)
	}
	ctx := canvasTestContext("user-canvas-ops")
	create := CanvasOperationsRequest{
		MutationID: "mut-create-1",
		Operations: []CanvasOperation{{
			Type: "create_canvas",
			ID:   "canvas-ops-1",
			Patch: map[string]json.RawMessage{
				"title": json.RawMessage(`"测试画布"`),
			},
		}},
	}
	created, err := ApplyCanvasOperations(ctx, "canvas-ops-1", create)
	if err != nil {
		t.Fatal(err)
	}
	if created.Revision != 1 {
		t.Fatalf("revision = %d", created.Revision)
	}
	replay, err := ApplyCanvasOperations(ctx, "canvas-ops-1", create)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.Replayed {
		t.Fatal("expected replay")
	}
	mismatch := create
	mismatch.Operations = []CanvasOperation{{Type: "create_canvas", ID: "canvas-ops-1", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"另一份"`)}}}
	if _, err := ApplyCanvasOperations(ctx, "canvas-ops-1", mismatch); err == nil {
		t.Fatal("expected mutation id reuse error")
	}

	base := created.Revision
	lease, err := ChangeCanvasEditLease(ctx, "canvas-ops-1", CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-a", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	other := canvasTestContext("user-canvas-ops")
	if _, err := ChangeCanvasEditLease(other, "canvas-ops-1", CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-b", Action: "acquire"}); err == nil {
		t.Fatal("expected lease conflict")
	}
	node, _ := json.Marshal(map[string]any{"id": "node-1", "type": "text", "title": "标题", "metadata": map[string]any{"content": "hello"}})
	if _, err := ApplyCanvasOperations(ctx, "canvas-ops-1", CanvasOperationsRequest{
		MutationID:   "mut-node-1",
		BaseRevision: &base,
		Operations:   []CanvasOperation{{Type: "create_node", Node: node}},
		EditProofs:   []CanvasEditProof{{NodeID: "node-1", SessionID: "session-a", Token: lease.Token}},
	}); err != nil {
		t.Fatal(err)
	}
	status, err := CanvasSyncStatus(ctx, "canvas-ops-1")
	if err != nil {
		t.Fatal(err)
	}
	if status.Agent != nil {
		t.Fatalf("agent = %#v", status.Agent)
	}
	if status.Revision != 2 {
		t.Fatalf("revision = %d", status.Revision)
	}
	_ = lease
}

func TestCanvasProjectsPageAndTeamKeyWidth(t *testing.T) {
	if _, err := repository.DB(); err != nil {
		t.Fatal(err)
	}
	owner := "t:team-12345678-1234-1234-1234-1234567890ab"
	if len(owner) > 80 {
		t.Fatalf("owner key too long: %d", len(owner))
	}
	now := "2026-12-18T00:00:00Z"
	for i, title := range []string{"阿尔法", "贝塔画布"} {
		raw, _ := json.Marshal(map[string]any{
			"id": title, "title": title, "createdAt": now, "updatedAt": now,
			"nodes": []any{map[string]any{"id": "n1", "type": "image"}},
		})
		if _, err := repository.SaveUserCanvasProject(model.CanvasProject{
			UserID: owner, ID: title, ProjectData: string(raw), Revision: 1, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		_ = i
	}
	projects, total, err := repository.ListUserCanvasProjectsPage(owner, 1, 40, "贝塔", "name")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(projects) != 1 || projects[0].ID != "贝塔画布" {
		t.Fatalf("page = %#v total=%d", projects, total)
	}
}

func TestCanvasEditLeaseWorksWhenStorageReadOnly(t *testing.T) {
	if _, err := repository.DB(); err != nil {
		t.Fatal(err)
	}
	userID := "user-canvas-readonly"
	ctx := canvasTestContext(userID)
	if _, err := ApplyCanvasOperations(ctx, "canvas-readonly-1", CanvasOperationsRequest{
		MutationID: "mut-readonly-create",
		Operations: []CanvasOperation{{
			Type: "create_canvas",
			ID:   "canvas-readonly-1",
			Patch: map[string]json.RawMessage{
				"title": json.RawMessage(`"只映画布"`),
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CreateResource(&model.Resource{
		ID: "res-readonly-1", UserID: userID, Kind: "image", Status: model.ResourceStatusReady,
		Provider: "local", ObjectKey: "readonly", MimeType: "image/png", Size: 21 << 30,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.MarkUserStorageOverLimit(userID, time.Now().UTC().Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	InvalidateStorageStatus(userID)
	if _, err := ApplyCanvasOperations(ctx, "canvas-readonly-1", CanvasOperationsRequest{
		MutationID: "mut-readonly-write",
		Operations: []CanvasOperation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"不可写"`), BeforeValue: json.RawMessage(`"只映画布"`)}},
	}); err == nil {
		t.Fatal("expected readonly write rejection")
	}
	lease, err := ChangeCanvasEditLease(ctx, "canvas-readonly-1", CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-ro", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	if lease.Token == "" {
		t.Fatal("expected lease token in readonly mode")
	}
}

func TestApplyCanvasOperationsHardCutContracts(t *testing.T) {
	if _, err := repository.DB(); err != nil {
		t.Fatal(err)
	}
	ctx := canvasTestContext("user-canvas-hardcut")
	if _, err := ApplyCanvasOperations(ctx, "canvas-hardcut-1", CanvasOperationsRequest{
		MutationID: "mut-missing-create",
		Operations: []CanvasOperation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"x"`), BeforeValue: json.RawMessage(`null`)}},
	}); err == nil {
		t.Fatal("expected missing canvas without create_canvas")
	}
	if _, err := ApplyCanvasOperations(ctx, "canvas-hardcut-1", CanvasOperationsRequest{
		MutationID: "mut-create-forbidden-patch",
		Operations: []CanvasOperation{{
			Type: "create_canvas",
			ID:   "canvas-hardcut-1",
			Patch: map[string]json.RawMessage{
				"title":     json.RawMessage(`"硬切"`),
				"createdAt": json.RawMessage(`"2026-12-18T00:00:00Z"`),
			},
		}},
	}); err == nil {
		t.Fatal("expected create_canvas createdAt rejection")
	}
	created, err := ApplyCanvasOperations(ctx, "canvas-hardcut-1", CanvasOperationsRequest{
		MutationID: "mut-create-ok",
		Operations: []CanvasOperation{{
			Type:  "create_canvas",
			ID:    "canvas-hardcut-1",
			Patch: map[string]json.RawMessage{"title": json.RawMessage(`"硬切"`)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyCanvasOperations(ctx, "canvas-hardcut-1", CanvasOperationsRequest{
		MutationID: "mut-proof-empty-token",
		Operations: []CanvasOperation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"下一标题"`), BeforeValue: json.RawMessage(`"硬切"`)}},
		EditProofs: []CanvasEditProof{{NodeID: "n1", SessionID: "s1", Token: ""}},
	}); err == nil {
		t.Fatal("expected empty proof token rejection")
	}
	if _, err := ChangeCanvasEditLease(ctx, "canvas-hardcut-1", CanvasEditLeaseRequest{NodeID: "n1", SessionID: "s1"}); err == nil {
		t.Fatal("expected missing lease action rejection")
	}
	lease, err := ChangeCanvasEditLease(ctx, "canvas-hardcut-1", CanvasEditLeaseRequest{NodeID: "n1", SessionID: "s1", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ChangeCanvasEditLease(ctx, "canvas-hardcut-1", CanvasEditLeaseRequest{NodeID: "n1", SessionID: "s2", Token: lease.Token, Action: "release"}); err == nil {
		t.Fatal("expected mismatched release rejection")
	}
	before := map[string]any{"title": "硬切", "nodes": []any{}, "connections": []any{}}
	after := map[string]any{
		"title": "受信标题",
		"nodes": []any{map[string]any{
			"id": "img-1", "type": "image",
			"metadata": map[string]any{"storageKey": "resource:missing-res", "assetId": ""},
		}},
		"connections": []any{},
	}
	trusted, err := ApplyTrustedCanvasDocuments(ctx, "canvas-hardcut-1", "mut-trusted-1", before, after, created.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if trusted.Revision <= created.Revision {
		t.Fatalf("trusted revision = %d", trusted.Revision)
	}
}

func TestDiffCanvasDocumentsLeafPatch(t *testing.T) {
	before := map[string]any{
		"title":       "A",
		"nodes":       []any{map[string]any{"id": "n1", "type": "text", "metadata": map[string]any{"content": "old", "prompt": "p"}}},
		"connections": []any{},
	}
	after := map[string]any{
		"title":       "B",
		"nodes":       []any{map[string]any{"id": "n1", "type": "text", "metadata": map[string]any{"content": "new", "prompt": "p"}}},
		"connections": []any{},
	}
	ops := DiffCanvasDocuments(before, after)
	if len(ops) != 2 {
		t.Fatalf("ops = %#v", ops)
	}
	if ops[0].Type != "patch_node" || ops[0].Patch["metadata.content"] == nil || ops[0].Before["metadata.content"] == nil {
		t.Fatalf("leaf patch = %#v", ops[0])
	}
	if ops[1].Type != "set_field" || ops[1].Field != "title" {
		t.Fatalf("set_field = %#v", ops[1])
	}
}
