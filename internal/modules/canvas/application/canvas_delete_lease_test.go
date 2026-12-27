package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
)

// TestCanvasDeleteChecksLeaseBeforeAgentPurge 验证单删与批删画布时先校验全部目标画布的编辑租约，
// 只要存在活跃编辑租约立即拒绝且绝不触发 AgentBusy/AgentPurge；租约释放但 Agent 活跃时同样不调用 AgentPurge。
func TestCanvasDeleteChecksLeaseBeforeAgentPurge(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("owner-del-order")
	createSyncTestCanvas(t, projects, ctx, "c-del-1")
	createSyncTestCanvas(t, projects, ctx, "c-del-2")

	// 为第二个画布持有活跃编辑租约（批量删除包含 c-del-1 与 c-del-2 时整批必须先拦下）。
	repo := canvasrepo.NewStore(store)
	if _, err := repo.ChangeCanvasEditLease("owner-del-order", "c-del-2",
		canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "sess-1", Token: "tok-1"},
		"acquire", "tok-1", time.Now().UTC(),
	); err != nil {
		t.Fatalf("acquire edit lease: %v", err)
	}

	busyCalls := 0
	purgeCalls := 0
	agentBusy := false
	projects.AgentBusy = func(_ *gorm.DB, _ string, canvasIDs []string) (map[string]canvassvc.CanvasAgentActivityView, error) {
		busyCalls++
		if agentBusy {
			return map[string]canvassvc.CanvasAgentActivityView{
				canvasIDs[0]: {RunID: "run-1", Status: "running"},
			}, nil
		}
		return map[string]canvassvc.CanvasAgentActivityView{}, nil
	}
	projects.AgentPurge = func(_ context.Context, _ *gorm.DB, _ string, _ []string) error {
		purgeCalls++
		return nil
	}

	// 1. 单删命中活跃租约：返回编辑租约冲突，且 AgentBusy/AgentPurge 零调用。
	err := projects.DeleteCurrentUserCanvasProject(ctx, "c-del-2")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasEditLeaseConflict {
		t.Fatalf("single delete with active lease must return lease conflict, got %v", err)
	}
	if busyCalls != 0 || purgeCalls != 0 {
		t.Fatalf("active lease must block before AgentBusy/AgentPurge: busyCalls=%d purgeCalls=%d", busyCalls, purgeCalls)
	}

	// 2. 批删（首个无租约、第二个有租约）：仍须先拦截租约冲突，零调用 AgentPurge。
	err = projects.DeleteCurrentUserCanvasProjects(ctx, []string{"c-del-1", "c-del-2"})
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasEditLeaseConflict {
		t.Fatalf("batch delete with active lease must return lease conflict, got %v", err)
	}
	if busyCalls != 0 || purgeCalls != 0 {
		t.Fatalf("batch delete with active lease must not invoke AgentBusy/AgentPurge: busyCalls=%d purgeCalls=%d", busyCalls, purgeCalls)
	}

	// 3. 释放租约后，若 Agent 仍活跃：调用 AgentBusy 后拦截，不调用 AgentPurge。
	if _, err := repo.ChangeCanvasEditLease("owner-del-order", "c-del-2",
		canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "sess-1", Token: "tok-1"},
		"release", "", time.Now().UTC(),
	); err != nil {
		t.Fatalf("release edit lease: %v", err)
	}
	agentBusy = true
	err = projects.DeleteCurrentUserCanvasProjects(ctx, []string{"c-del-1", "c-del-2"})
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasAgentBusy {
		t.Fatalf("busy agent must reject delete with canvas_agent_busy, got %v", err)
	}
	if busyCalls != 1 || purgeCalls != 0 {
		t.Fatalf("busy agent must stop before AgentPurge: busyCalls=%d purgeCalls=%d", busyCalls, purgeCalls)
	}

	// 4. 租约与 Agent 均空闲：正常调用 AgentPurge 并立即物理硬删两个画布。
	agentBusy = false
	if err := projects.DeleteCurrentUserCanvasProjects(ctx, []string{"c-del-1", "c-del-2"}); err != nil {
		t.Fatalf("delete after lease released and agent idle: %v", err)
	}
	if busyCalls != 2 || purgeCalls != 1 {
		t.Fatalf("expected busyCalls=2 purgeCalls=1, got busy=%d purge=%d", busyCalls, purgeCalls)
	}
	for _, id := range []string{"c-del-1", "c-del-2"} {
		loaded, found, findErr := repo.FindUserCanvasProject("owner-del-order", id)
		if findErr != nil || found {
			t.Fatalf("project %s should be physically deleted: loaded=%+v found=%v err=%v", id, loaded, found, findErr)
		}
	}
}
