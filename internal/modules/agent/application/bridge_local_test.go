package application

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"mfncanvas/internal/modules/agent/application/payment"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

type fakeLocalBridge struct {
	mu            sync.Mutex
	activeDevices bool
	submitted     []agentdto.LocalBridgeJobInput
	cancelled     []string
}

func (f *fakeLocalBridge) HasActiveDevices(_ context.Context, _ string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.activeDevices, nil
}

func (f *fakeLocalBridge) ListDevices(_ context.Context, _ string) (any, error) {
	return map[string]any{
		"devices": []map[string]any{{"id": "dev-1", "name": "Mac Studio", "connectionState": "online"}},
	}, nil
}

func (f *fakeLocalBridge) ListCapabilities(_ context.Context, _, deviceID, serverAlias, toolName string) (any, error) {
	return map[string]any{
		"deviceId":    deviceID,
		"serverAlias": serverAlias,
		"toolName":    toolName,
	}, nil
}

func (f *fakeLocalBridge) PreviewJob(_ context.Context, _ string, req agentdto.LocalBridgeJobInput) (agentdto.LocalBridgeJobPreview, error) {
	return agentdto.LocalBridgeJobPreview{
		Kind:        "bridge",
		Title:       "确认在本地电脑执行操作",
		Description: "将向 Mac Studio 派发 " + req.Command,
		Items: []agentdto.LocalBridgePreviewItem{{
			Operation: req.Command,
			Summary:   req.Summary,
			Details:   []string{"目标设备：" + req.DeviceID},
		}},
	}, nil
}

func (f *fakeLocalBridge) SubmitJob(_ context.Context, _ string, req agentdto.LocalBridgeJobInput) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitted = append(f.submitted, req)
	return map[string]any{"id": "bjob-1", "operationId": req.OperationID, "command": req.Command, "executionPhase": "queued"}, nil
}

func (f *fakeLocalBridge) GetJob(_ context.Context, _, jobID string, waitSec int) (any, error) {
	return map[string]any{"id": jobID, "waitSec": waitSec, "executionPhase": "succeeded"}, nil
}

func (f *fakeLocalBridge) CancelJob(_ context.Context, _, jobID, reason string) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, jobID+":"+reason)
	return map[string]any{"id": jobID, "cancelIntent": "requested"}, nil
}

func TestLocalBridgeToolsAutoModeNonShellDirectAndShellRequiresApproval(t *testing.T) {
	ctx := context.Background()
	canvas := &fakeCanvas{
		project: agentdto.CanvasProjectSnapshot{ID: "p1", Title: "Project", Revision: 3},
	}
	bridgePort := &fakeLocalBridge{
		activeDevices: false,
	}
	db, svc := newTestService(t, Ports{
		Workspace: WorkspacePorts{Canvas: canvas},
		Media:     MediaPorts{Catalog: &fakeCatalog{}},
		Execution: ExecutionPorts{LocalBridge: bridgePort},
	})
	svc.closed.Store(true)

	// 1. 无活跃设备时建 Run，LocalBridgeAvailable=false，工具调用被运行条件门禁拦截。
	respHidden, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ProjectID: "p1", ConversationID: "c-hidden", Prompt: "检查设备", IdempotencyKey: "idem-hidden", MaxCredits: 50,
	})
	if err != nil {
		t.Fatalf("CreateRun hidden failed: %v", err)
	}
	hiddenRun, _, err := svc.store.GetRun(ctx, respHidden.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	hiddenState, err := parseRunState(hiddenRun.StateJSON)
	if err != nil || hiddenState.LocalBridgeAvailable {
		t.Fatalf("expected LocalBridgeAvailable=false, got state=%+v err=%v", hiddenState, err)
	}

	// 2. 开启活跃设备并将会话设为 auto 模式。
	bridgePort.mu.Lock()
	bridgePort.activeDevices = true
	bridgePort.mu.Unlock()

	curPerm, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
	if err != nil {
		t.Fatalf("read SessionAccess failed: %v", err)
	}
	curPerm.Mode = "auto"
	curPerm.MaxCreditsMicrocredits = 100_000_000
	if _, err := svc.SessionAccess(ctx, "u1", curPerm, true); err != nil {
		t.Fatalf("SessionAccess auto failed: %v", err)
	}

	run := insertActiveRun(t, svc, func(r *agentdto.AgentRun) {
		st, _ := parseRunState(r.StateJSON)
		st.LocalBridgeAvailable = true
		r.StateJSON = testStateJSON(t, st)
	})
	fence := runFenceFromRun(run)

	// 2a. 只读查询返回 untrustedData=true。
	listResp, err := svc.HandleTool(ctx, fence, agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: run.ID, CallID: "call-list-dev",
		Name: "bridge_list_devices", Arguments: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("bridge_list_devices failed: %v", err)
	}
	if listResp.Details["ok"] != true || listResp.Details["untrustedData"] != true {
		t.Fatalf("unexpected list_devices result: %+v", listResp.Details)
	}

	// 2b. auto 模式下非 Shell 命令（probe.system）直接放行派发 SubmitJob，不停驻审批。
	probeArgs, _ := json.Marshal(map[string]any{
		"deviceId":  "dev-1",
		"command":   "probe.system",
		"arguments": map[string]any{},
		"summary":   "探测系统硬件",
	})
	probeResp, err := svc.HandleTool(ctx, fence, agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: run.ID, CallID: "call-probe-auto",
		Name: "bridge_submit_job", Arguments: probeArgs,
	})
	if err != nil {
		t.Fatalf("bridge_submit_job auto non-shell failed: %v", err)
	}
	if probeResp.Terminate || probeResp.Details["ok"] != true || probeResp.Details["submitted"] != true {
		t.Fatalf("expected direct dispatch in auto mode for non-shell command, got terminate=%v result=%+v", probeResp.Terminate, probeResp.Details)
	}
	if len(bridgePort.submitted) != 1 || bridgePort.submitted[0].Command != "probe.system" {
		t.Fatalf("unexpected submitted jobs after auto dispatch: %+v", bridgePort.submitted)
	}

	// 2c. 远程 Shell（shell.preset / shell.exec）已物理下线，在参数校验阶段即被硬拒，零派发且不创建审批卡。
	for _, blockedCmd := range []string{"shell.preset", "shell.exec"} {
		blockedArgs, _ := json.Marshal(map[string]any{
			"deviceId":  "dev-1",
			"command":   blockedCmd,
			"arguments": map[string]any{"cmd": "echo hello"},
			"summary":   "已下线的远程 Shell 命令",
		})
		blockedResp, blockedErr := svc.HandleTool(ctx, fence, agentdto.BridgeToolRequest{
			ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: run.ID, CallID: "call-blocked-" + blockedCmd,
			Name: "bridge_submit_job", Arguments: blockedArgs,
		})
		if blockedErr != nil {
			t.Fatalf("bridge_submit_job %s unexpected err: %v", blockedCmd, blockedErr)
		}
		if blockedResp.Terminate || blockedResp.Details["ok"] != false || blockedResp.Details["code"] != "invalid_arguments" {
			t.Fatalf("%s must be rejected as invalid_arguments, got terminate=%v result=%+v", blockedCmd, blockedResp.Terminate, blockedResp.Details)
		}
	}
	if len(bridgePort.submitted) != 1 {
		t.Fatalf("blocked shell commands must NOT dispatch, submitted=%d", len(bridgePort.submitted))
	}

	// 3. request_approval 模式下，受控创作命令（probe.system）必须走人工审批卡流程，禁止自动偷跑。
	reqPerm, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c-req-approve"}, false)
	if err != nil {
		t.Fatalf("read SessionAccess c-req-approve failed: %v", err)
	}
	reqPerm.Mode = "request_approval"
	if _, err := svc.SessionAccess(ctx, "u1", reqPerm, true); err != nil {
		t.Fatalf("set request_approval failed: %v", err)
	}
	reqRun := insertActiveRun(t, svc, func(r *agentdto.AgentRun) {
		r.ID = "run-test-req-approve"
		r.ConversationID = "c-req-approve"
		r.IdempotencyKey = "idem-req-approve"
		st, _ := parseRunState(r.StateJSON)
		st.LocalBridgeAvailable = true
		r.StateJSON = testStateJSON(t, st)
	})
	reqResp, err := svc.HandleTool(ctx, runFenceFromRun(reqRun), agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: reqRun.ID, CallID: "call-probe-req-approve",
		Name: "bridge_submit_job", Arguments: probeArgs,
	})
	if err != nil {
		t.Fatalf("bridge_submit_job in request_approval failed: %v", err)
	}
	if !reqResp.Terminate || reqResp.Details["code"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("probe.system in request_approval mode must park waiting_approval, got terminate=%v result=%+v", reqResp.Terminate, reqResp.Details)
	}
	if len(bridgePort.submitted) != 1 {
		t.Fatalf("request_approval mode must NOT direct dispatch before manual approval, submitted=%d", len(bridgePort.submitted))
	}

	parkedRun, _, err := svc.store.GetRun(ctx, reqRun.ID)
	if err != nil || parkedRun.WaitingCallID == "" {
		t.Fatalf("expected run WaitingCallID registered, got %+v err=%v", parkedRun, err)
	}
	// 模拟 Node 子进程收到 Terminate=true 退出收尾释放租约并进入 waiting_approval。
	if err := db.Model(&agentmodel.AgentRun{}).Where("id=?", reqRun.ID).Updates(map[string]any{
		"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil,
	}).Error; err != nil {
		t.Fatal(err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c-req-approve")
	if err != nil {
		t.Fatalf("ListActions failed: %v", err)
	}
	var bridgeCard *agentdto.ActionCard
	for i := range cards {
		if cards[i].Intent.RunID == reqRun.ID && cards[i].Intent.Stage == "bridge" && cards[i].Approval.State == "pending" {
			bridgeCard = &cards[i]
			break
		}
	}
	if bridgeCard == nil {
		t.Fatalf("expected pending bridge action card, got %+v", cards)
	}

	// 禁止自动来源偷跑批准 Stage="bridge"。
	if _, autoErr := svc.decideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: bridgeCard.Approval.ID, ProjectID: "p1", ConversationID: "c-req-approve",
		Version: bridgeCard.Intent.Version, Digest: bridgeCard.Intent.Digest, Key: "auto-try", Decision: "approved",
	}, payment.AuthorizationAuto); autoErr == nil {
		t.Fatal("auto authorization must be forbidden for Stage=bridge")
	}

	// 用户人工批准后，事务外派发 SubmitJob 并唤醒 Run 回到 queued。
	decided, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: bridgeCard.Approval.ID, ProjectID: "p1", ConversationID: "c-req-approve",
		Version: bridgeCard.Intent.Version, Digest: bridgeCard.Intent.Digest, Key: "manual-approve-1", Decision: "approved",
	})
	if err != nil {
		t.Fatalf("DecideAction manual approve failed: %v", err)
	}
	if decided.Approval.State != "approved" || decided.Attempt.State != "completed" {
		t.Fatalf("expected approved+completed bridge card, got %+v", decided)
	}
	if len(bridgePort.submitted) != 2 || bridgePort.submitted[1].Command != "probe.system" {
		t.Fatalf("expected probe.system dispatched after manual approval, got %+v", bridgePort.submitted)
	}
	resumedRun, _, err := svc.store.GetRun(ctx, reqRun.ID)
	if err != nil || resumedRun.Status != agentdto.RunStatusQueued {
		t.Fatalf("expected run woken to queued after approval, got %+v err=%v", resumedRun, err)
	}

	// 4. 测试 bridge_cancel_job 同样在 auto 模式下强制进入人工审批，批准后执行 CancelJob。
	run2 := insertActiveRun(t, svc, func(r *agentdto.AgentRun) {
		r.ID = "run-test-cancel"
		r.IdempotencyKey = "idem-cancel"
		st, _ := parseRunState(r.StateJSON)
		st.LocalBridgeAvailable = true
		r.StateJSON = testStateJSON(t, st)
	})
	cancelResp, err := svc.HandleTool(ctx, runFenceFromRun(run2), agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: run2.ID, CallID: "call-cancel-1",
		Name: "bridge_cancel_job", Arguments: json.RawMessage(`{"jobId":"bjob-1","reason":"用户终止"}`),
	})
	if err != nil || !cancelResp.Terminate || cancelResp.Details["code"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("bridge_cancel_job must require approval, got err=%v terminate=%v res=%+v", err, cancelResp.Terminate, cancelResp.Details)
	}
	if err := db.Model(&agentmodel.AgentRun{}).Where("id=?", run2.ID).Updates(map[string]any{
		"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil,
	}).Error; err != nil {
		t.Fatal(err)
	}
	allCards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	var cancelCard *agentdto.ActionCard
	for i := range allCards {
		if allCards[i].Intent.Tool == "bridge_cancel_job" {
			cancelCard = &allCards[i]
			break
		}
	}
	if cancelCard == nil {
		t.Fatal("missing bridge_cancel_job action card")
	}
	decidedCancel, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: cancelCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: cancelCard.Intent.Version, Digest: cancelCard.Intent.Digest, Key: "manual-cancel-1", Decision: "approved",
	})
	if err != nil || decidedCancel.Attempt.State != "completed" {
		t.Fatalf("approve cancel failed: card=%+v err=%v", decidedCancel, err)
	}
	if len(bridgePort.cancelled) != 1 || bridgePort.cancelled[0] != "bjob-1:用户终止" {
		t.Fatalf("expected CancelJob called, got %+v", bridgePort.cancelled)
	}
}
