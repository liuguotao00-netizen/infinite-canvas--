package bootstrap

import (
	"mfncanvas/internal/bootstrap/agentadapters"
	agentapp "mfncanvas/internal/modules/agent/application"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	settingssvc "mfncanvas/internal/modules/settings/service"

	"gorm.io/gorm"

	userssvc "mfncanvas/internal/modules/users/service"

	canvassvc "mfncanvas/internal/modules/canvas/service"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"

	"context"
	"encoding/json"
	"mfncanvas/internal/modules/billing/team"
	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/kernel"

	storagerepository "mfncanvas/internal/modules/storage/repository"

	usersdto "mfncanvas/internal/modules/users/dto"
	"testing"
	"time"
)

func canvasTestContext(userID string) context.Context {
	return userssvc.WithUser(context.Background(), usersdto.AuthUser{ID: userID, Username: userID, Role: usersdto.UserRoleUser})
}

func TestCanvasOwnerKeyPersonalEqualsUserID(t *testing.T) {
	ctx := canvasTestContext("user-owner-1")
	got, err := canvasapp.CanvasOwnerKeyFromContext(ctx, func(c context.Context) (string, bool) {
		user, ok := userssvc.UserFromContext(c)
		return user.ID, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "user-owner-1" {
		t.Fatalf("ownerKey = %q", got)
	}
	if team.TeamContentKey("team-abc") != "t:team-abc" {
		t.Fatal(team.TeamContentKey("team-abc"))
	}
	if id, ok := team.TeamIDFromContentKey("t:team-abc"); !ok || id != "team-abc" {
		t.Fatalf("team id = %q ok=%v", id, ok)
	}
}

func TestApplyCanvasOperationsDigestAndLease(t *testing.T) {
	store := openTestStore(t)
	app := newBootstrapTestEnv(t, store)

	ctx := canvasTestContext("user-canvas-ops")
	create := canvassvc.CanvasOperationsRequest{
		MutationID: "mut-create-1",
		Operations: []document.Operation{{
			Type: "create_canvas",
			ID:   "canvas-ops-1",
			Patch: map[string]json.RawMessage{
				"title": json.RawMessage(`"测试画布"`),
			},
		}},
	}
	created, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", create)
	if err != nil {
		t.Fatal(err)
	}
	if created.Revision != 1 {
		t.Fatalf("revision = %d", created.Revision)
	}
	replay, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", create)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.Replayed {
		t.Fatal("expected replay")
	}
	mismatch := create
	mismatch.Operations = []document.Operation{{Type: "create_canvas", ID: "canvas-ops-1", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"另一份"`)}}}
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", mismatch); err == nil {
		t.Fatal("expected mutation id reuse error")
	}

	lease, err := testProjectsForEnv(app).ChangeCanvasEditLease(ctx, "canvas-ops-1", canvassvc.CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-a", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	other := canvasTestContext("user-canvas-ops")
	if _, err := testProjectsForEnv(app).ChangeCanvasEditLease(other, "canvas-ops-1", canvassvc.CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-b", Action: "acquire"}); err == nil {
		t.Fatal("expected lease conflict")
	}
	node, _ := json.Marshal(map[string]any{"id": "node-1", "type": "text", "title": "标题", "metadata": map[string]any{"content": "hello"}})
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", canvassvc.CanvasOperationsRequest{
		MutationID:   "mut-node-1",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "create_node", Node: node}},
		EditProofs:   []canvasmodel.CanvasEditProof{{NodeID: "node-1", SessionID: "session-a", Token: lease.Token}},
	}); err != nil {
		t.Fatal(err)
	}
	// 叶子路径字段级并发合并：基于旧 BaseRevision=1 修改未冲突的顶层字段 title 直接合并成功并递增 Revision。
	merged, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", canvassvc.CanvasOperationsRequest{
		MutationID:   "mut-stale-base-merge",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"合并标题"`), BeforeValue: json.RawMessage(`"测试画布"`)}},
	})
	if err != nil || merged.Revision != 3 {
		t.Fatalf("non-conflicting stale baseRevision should merge cleanly: result=%+v err=%v", merged, err)
	}
	// 同一冲突字段（title 已被修改为 "合并标题"，再次以旧 beforeValue "测试画布" 写入）必须返回 canvas_field_conflict。
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", canvassvc.CanvasOperationsRequest{
		MutationID:   "mut-stale-title-conflict",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"过期"`), BeforeValue: json.RawMessage(`"测试画布"`)}},
	}); err == nil {
		t.Fatal("conflicting field write must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("conflicting field err = %v", err)
	}
	status, err := testProjectsForEnv(app).CanvasSyncStatus(ctx, "canvas-ops-1")
	if err != nil {
		t.Fatal(err)
	}
	if status.Revision != 3 {
		t.Fatalf("revision = %d", status.Revision)
	}
	// 同一 mutationId 的业务身份包含 baseRevision：更改 baseRevision 视为键异参，而不是兼容旧摘要重放。
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", canvassvc.CanvasOperationsRequest{
		MutationID:   "mut-node-1",
		BaseRevision: 99,
		Operations:   []document.Operation{{Type: "create_node", Node: node}},
		EditProofs:   []canvasmodel.CanvasEditProof{{NodeID: "node-1", SessionID: "session-a", Token: lease.Token}},
	}); err == nil {
		t.Fatal("changed baseRevision for same mutationId must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonCanvasMutationIDReused {
		t.Fatalf("changed baseRevision err = %v", err)
	}
	// 已提交回执优先于版本与租约校验：临时 editProofs 不属于业务摘要，即使凭证失效或换了会话也可读回回执。
	if replay, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-ops-1", canvassvc.CanvasOperationsRequest{
		MutationID:   "mut-node-1",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "create_node", Node: node}},
		EditProofs:   []canvasmodel.CanvasEditProof{{NodeID: "node-1", SessionID: "session-b", Token: "expired-token"}},
	}); err != nil || !replay.Replayed || replay.Revision != 2 {
		t.Fatalf("receipt replay should ignore stale baseRevision and refreshed proofs: %+v err=%v", replay, err)
	}
	_ = lease
}

func TestCanvasProjectsPageAndTeamKeyWidth(t *testing.T) {
	store := openTestStore(t)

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
		if _, err := canvasrepository.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
			OwnerKey: owner, ID: title, ProjectData: string(raw), Revision: 1, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		_ = i
	}
	projects, total, err := canvasrepository.NewStore(store).ListUserCanvasProjectsPage(owner, 1, 40, "贝塔", "name")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(projects) != 1 || projects[0].ID != "贝塔画布" {
		t.Fatalf("page = %#v total=%d", projects, total)
	}
}

func TestCanvasEditLeaseWorksWhenStorageReadOnly(t *testing.T) {
	store := openTestStore(t)
	app := newBootstrapTestEnv(t, store)

	userID := "user-canvas-readonly"
	ctx := canvasTestContext(userID)
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-readonly-1", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-readonly-create",
		Operations: []document.Operation{{
			Type: "create_canvas",
			ID:   "canvas-readonly-1",
			Patch: map[string]json.RawMessage{
				"title": json.RawMessage(`"只映画布"`),
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-readonly-1", UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "readonly", MimeType: "image/png", Size: 21 << 30,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := storagerepository.NewStore(store).MarkUserStorageOverLimit(userID, time.Now().UTC().Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	app.storageRuntime.Invalidate(userID)
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-readonly-1", canvassvc.CanvasOperationsRequest{
		MutationID:   "mut-readonly-write",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"不可写"`), BeforeValue: json.RawMessage(`"只映画布"`)}},
	}); err == nil {
		t.Fatal("expected readonly write rejection")
	}
	lease, err := testProjectsForEnv(app).ChangeCanvasEditLease(ctx, "canvas-readonly-1", canvassvc.CanvasEditLeaseRequest{NodeID: "node-1", SessionID: "session-ro", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	if lease.Token == "" {
		t.Fatal("expected lease token in readonly mode")
	}
}

func TestApplyCanvasOperationsHardCutContracts(t *testing.T) {
	store := openTestStore(t)
	app := newBootstrapTestEnv(t, store)

	ctx := canvasTestContext("user-canvas-hardcut")
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-hardcut-1", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-missing-create",
		Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"x"`), BeforeValue: json.RawMessage(`null`)}},
	}); err == nil {
		t.Fatal("expected missing canvas without create_canvas")
	}
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-hardcut-1", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-create-forbidden-patch",
		Operations: []document.Operation{{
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
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-hardcut-1", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-create-ok",
		Operations: []document.Operation{{
			Type:  "create_canvas",
			ID:    "canvas-hardcut-1",
			Patch: map[string]json.RawMessage{"title": json.RawMessage(`"硬切"`)},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := testProjectsForEnv(app).ApplyCanvasOperations(ctx, "canvas-hardcut-1", canvassvc.CanvasOperationsRequest{
		MutationID:   "mut-proof-empty-token",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"下一标题"`), BeforeValue: json.RawMessage(`"硬切"`)}},
		EditProofs:   []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "s1", Token: ""}},
	}); err == nil {
		t.Fatal("expected empty proof token rejection")
	}
	if _, err := testProjectsForEnv(app).ChangeCanvasEditLease(ctx, "canvas-hardcut-1", canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "s1"}); err == nil {
		t.Fatal("expected missing lease action rejection")
	}
	lease, err := testProjectsForEnv(app).ChangeCanvasEditLease(ctx, "canvas-hardcut-1", canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "s1", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testProjectsForEnv(app).ChangeCanvasEditLease(ctx, "canvas-hardcut-1", canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "s2", Token: lease.Token, Action: "release"}); err == nil {
		t.Fatal("expected mismatched release rejection")
	}

}

func testProjectsForEnv(env *bootstrapTestEnv) canvasapp.CanvasProjects {
	activity := agentadapters.CanvasAgentActivityAdapter{Agent: agentapp.NewService(env.store, agentapp.Ports{}, agentapp.Config{}, nil, nil)}
	return canvasapp.CanvasProjects{
		CanvasDocumentService: canvasapp.CanvasDocumentService{
			Store: env.store, OwnerKey: canvasOwnerKey, RequireWritable: env.storage.RequireStorageWritableInTx,
			ContainsInlineMedia: userssvc.ContainsInlineMediaDataURL, ActiveAssets: userssvc.ActiveAssetPayloads,
			AssetBytes: userssvc.StructuredAssetBytes, WithQuota: env.storageRuntime.WithQuota,
			Limits: func(tx *gorm.DB) (int64, int64, error) {
				policy, err := settingssvc.ReadRuntimePolicy(tx)
				return int64(policy.Resource.CanvasCount), settingssvc.Megabytes(policy.Resource.StructuredDataMB), err
			},
		},
		AgentActivity:           activity.Activity,
		AgentBusy:               activity.Busy,
		ReleaseStorageResources: env.storage.ReleaseUnreferencedResourcesTx,
		AfterStorageResourcesReleased: func(ownerKey string) {
			env.storage.InvalidateAccountStorageUsage(ownerKey)
			env.storage.RefreshStorageJobBacklog()
		},
	}
}
