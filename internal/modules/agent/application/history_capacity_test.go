package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
)

type fakeRuntimePolicy struct {
	info agentdto.RuntimePolicyInfo
	err  error
}

func (f fakeRuntimePolicy) ReadRuntimePolicy(context.Context) (agentdto.RuntimePolicyInfo, error) {
	return f.info, f.err
}

func capacitySnapshot(rev, padBytes int) string {
	return fmt.Sprintf(`{"type":"session","version":3,"rev":%d,"pad":"%s"}`, rev, strings.Repeat("x", padBytes)) + "\n"
}

func TestSessionSnapshotHistoryCapacityEvictsOldestAndKeepsLatestRevision(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	ports.Execution.RuntimePolicy = fakeRuntimePolicy{info: agentdto.RuntimePolicyInfo{AgentHistoryMB: 1}}
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	now := time.Now().UTC()
	oldRun := &agentdto.AgentRun{
		ID: "run-old-capacity", UserID: "u1", ProjectID: "p1", ConversationID: "c-old-old",
		Status: agentdto.RunStatusCompleted, IdempotencyKey: "idem-old-capacity", RequestHash: "hash",
		Revision: 1, CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour),
	}
	if err := svc.store.CreateRun(ctx, oldRun); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreatePiSession(ctx, &agentmodel.AgentPiSession{
		ID: "ps-old-capacity", ConversationID: "c-old-old", RunID: oldRun.ID, Revision: 1,
		SessionJSONL: strings.Repeat("x", 700_000), CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	insertActiveRun(t, svc, nil)
	if err := svc.saveSessionSnapshot(ctx, testFence(testRunID), capacitySnapshot(1, 500_000)); err != nil {
		t.Fatalf("首次快照应按容量清理最旧会话: %v", err)
	}
	if _, found, err := svc.store.LatestPiSessionByRun(ctx, oldRun.ID); err != nil || found {
		t.Fatalf("最旧会话快照应被容量回收: found=%v err=%v", found, err)
	}
	current, found, err := svc.store.LatestPiSessionByRun(ctx, testRunID)
	if err != nil || !found || current.Revision != 1 {
		t.Fatalf("当前快照未保存: %+v found=%v err=%v", current, found, err)
	}
	// 同一 Run 只保留最新 revision，避免历史容量被重复副本占满。
	if err := svc.saveSessionSnapshot(ctx, testFence(testRunID), capacitySnapshot(2, 200_000)); err != nil {
		t.Fatalf("第二版快照保存失败: %v", err)
	}
	var revisionCount int64
	if err := svc.store.DB().Model(&agentmodel.AgentPiSession{}).Where("run_id = ?", testRunID).Count(&revisionCount).Error; err != nil || revisionCount != 1 {
		t.Fatalf("同一 Run 应仅保留最新快照: count=%d err=%v", revisionCount, err)
	}
	current, _, _ = svc.store.LatestPiSessionByRun(ctx, testRunID)
	if current.Revision != 2 || !strings.Contains(current.SessionJSONL, `"rev":2`) {
		t.Fatalf("最新 revision/内容异常: %+v", current)
	}
	// 单快照超过账号容量必须显式失败，不写入、不无限增长。
	oversized := capacitySnapshot(3, 1_100_000)
	if err := svc.saveSessionSnapshot(ctx, testFence(testRunID), oversized); !errors.Is(err, repository.ErrPiSessionCapacityExceeded) {
		t.Fatalf("超容量快照应显式拒绝: %v", err)
	}
	currentAfter, _, _ := svc.store.LatestPiSessionByRun(ctx, testRunID)
	if currentAfter.Revision != 2 {
		t.Fatalf("失败快照不得覆盖最新快照: %+v", currentAfter)
	}

	// 运行时策略读取失败必须显式失败，不得静默按无限制保存。
	portsPolicyErr, _, _, _, _, _ := newTestPorts()
	portsPolicyErr.Execution.RuntimePolicy = fakeRuntimePolicy{err: errors.New("settings unavailable")}
	_, svcPolicyErr := newTestService(t, portsPolicyErr)
	svcPolicyErr.closed.Store(true)
	insertActiveRun(t, svcPolicyErr, nil)
	if err := svcPolicyErr.saveSessionSnapshot(ctx, testFence(testRunID), capacitySnapshot(1, 10)); !errors.Is(err, errAgentHistoryPolicy) {
		t.Fatalf("策略读取失败不得继续保存: %v", err)
	}
	if _, found, _ := svcPolicyErr.store.LatestPiSessionByRun(ctx, testRunID); found {
		t.Fatal("策略读取失败时不得写入快照")
	}
}

func TestRunFailsExplicitlyWhenHistoryCapacityExceededOrPolicyUnavailable(t *testing.T) {
	cases := []struct {
		name     string
		policy   fakeRuntimePolicy
		script   string
		wantCode string
	}{
		{
			name:   "capacity exceeded",
			policy: fakeRuntimePolicy{info: agentdto.RuntimePolicyInfo{AgentHistoryMB: 1}},
			script: `
const chunks = [];
for await (const chunk of process.stdin) chunks.push(chunk);
const snapshot = JSON.stringify({ type: "session", version: 3, pad: "x".repeat(1100000) }) + "\n";
process.stdout.write(JSON.stringify({ type: "session_snapshot", sessionJsonl: snapshot }) + "\n");
process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
`,
			wantCode: "agent_history_capacity_exceeded",
		},
		{
			name:   "policy unavailable",
			policy: fakeRuntimePolicy{err: errors.New("settings unavailable")},
			script: `
const chunks = [];
for await (const chunk of process.stdin) chunks.push(chunk);
process.stdout.write(JSON.stringify({ type: "session_snapshot", sessionJsonl: "{\"type\":\"session\",\"version\":3}\n" }) + "\n");
process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
`,
			wantCode: "agent_history_policy_unavailable",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ports, _, _, _, _, _ := newTestPorts()
			ports.Execution.RuntimePolicy = tc.policy
			ports.Runtime.Bridge = &testBridgePort{}
			script := writeFakeNodeScript(t, tc.script)
			manager := runtime.NewManager(runtime.Config{
				NodeBinary: "node", RuntimeScript: script, MaxProcesses: 1, QueueTimeout: time.Second,
				NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
			})
			ports.Runtime.Processes = manager
			_, svc := newTestService(t, ports)
			ctx := context.Background()
			created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
				ConversationID: "c1", ProjectID: "p1", Prompt: "测试历史容量", IdempotencyKey: "idem-" + tc.name,
				ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
			})
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, 5*time.Second, func() bool {
				run, found, loadErr := svc.store.GetRun(ctx, created.Run.ID)
				return loadErr == nil && found && run.Status == agentdto.RunStatusFailed
			}, "超限/策略异常应显式失败 Run")
			run, _, _ := svc.store.GetRun(ctx, created.Run.ID)
			if run.ErrorCode != tc.wantCode {
				t.Fatalf("want code %s got %+v", tc.wantCode, run)
			}
		})
	}
}
