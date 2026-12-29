package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
)

// loopbackBridgePort 为应用层测试提供真实 loopback Bridge，用于验证恢复后的模型步消费证据。
type loopbackBridgePort struct {
	calls atomic.Int32
}

func (p *loopbackBridgePort) Open(_ context.Context, fence agentdto.RunLeaseFence, handler BridgeHandler, _ func()) (BridgeSession, error) {
	const token = "bridge-token"
	mux := http.NewServeMux()
	mux.HandleFunc("/model", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req agentdto.BridgeModelRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if req.RunID == "" {
			req.RunID = fence.RunID
		}
		resp, err := handler.HandleModel(r.Context(), fence, req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		p.calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	server := httptest.NewServer(mux)
	return BridgeSession{URL: server.URL, Token: token, Close: server.Close}, nil
}

func (p *loopbackBridgePort) RenewRunSession(_ context.Context, _ string) error {
	return nil
}

func newRestartedService(t *testing.T, db *gorm.DB, ports Ports) *Service {
	t.Helper()
	svc := NewService(db, ports, Config{
		InstanceID: "restarted-instance", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	t.Cleanup(func() { svc.Close(time.Second) })
	return svc
}

func TestWaitingCallResumeAfterRestartAndAnswerReplay(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	script := writeFakeNodeScript(t, `
const chunks = [];
for await (const chunk of process.stdin) chunks.push(chunk);
const request = JSON.parse(Buffer.concat(chunks).toString("utf8"));
const resume = request.resume || {};
const stageKey = String(resume.details && resume.details.stageKey || "");
const workVersion = Number(resume.details && resume.details.workVersion || 0);
const ok = request.prompt === "" && resume.callId === "call-form" && String(resume.content).includes("蓝色") && stageKey !== "" && workVersion > 0;
if (!ok) {
  process.stdout.write(JSON.stringify({ type: "runtime_error", code: "resume_payload_invalid", message: JSON.stringify({ prompt: request.prompt, resume: request.resume }) }) + "\n");
} else {
  // 1) 有效会话快照包含稳定阶段标识：只证明已注入，不等于模型已消费。
  const snapshot = JSON.stringify({ type: "session", version: 3, injectedStageKey: stageKey }) + "\n";
  process.stdout.write(JSON.stringify({ type: "session_snapshot", sessionJsonl: snapshot }) + "\n");
  // 2) 后续模型步请求携带阶段标识：持久记录证明恢复载荷已被消费。
  const modelResp = await fetch(request.bridgeUrl + "/model", {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: "Bearer " + request.bearerToken },
    body: JSON.stringify({ protocolVersion: 1, runId: request.runId, messages: [{ role: "user", content: "沿用等待结果 " + stageKey }], tools: [] }),
  });
  if (!modelResp.ok) {
    process.stdout.write(JSON.stringify({ type: "runtime_error", code: "resume_model_failed", message: "model " + modelResp.status }) + "\n");
  } else {
    const body = await modelResp.json();
    if (body.errorCode) {
      process.stdout.write(JSON.stringify({ type: "runtime_error", code: body.errorCode, message: body.error || "" }) + "\n");
    } else {
      process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
    }
  }
}
`)
	manager := runtime.NewManager(runtime.Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: 2, QueueTimeout: time.Second,
		NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
	})
	loopbackBridge := &loopbackBridgePort{}
	ports.Runtime.Bridge = loopbackBridge
	ports.Runtime.Processes = manager
	db, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()

	proposal := agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "call-form", Name: "present_choices",
		Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"color","label":"颜色","kind":"single","options":["蓝色","红色"]}]}`)}
	resp, err := svc.HandleTool(ctx, testFence(testRunID), proposal)
	if err != nil || !resp.Terminate || resp.Details["waitingCallId"] == "" {
		t.Fatalf("present_choices 未登记等待调用: %+v err=%v", resp, err)
	}
	// 原进程结束：等待调用使 Run 进入 waiting_input 并释放租约，不标记完成。
	if err := svc.completeRun(testRunID, "owner-1", 1); err != nil {
		t.Fatal(err)
	}
	parked, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found || parked.Status != agentdto.RunStatusWaitingInput || parked.LeaseOwner != "" || parked.LeaseExpiresAt != nil {
		t.Fatalf("run 未进入等待输入状态: %+v err=%v", parked, err)
	}
	// 模拟进程重启：用同一 DB 新实例恢复。
	restarted := newRestartedService(t, db, ports)
	work, err := restarted.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
	if err != nil || work.Form == nil || work.Waiting == nil || work.Waiting.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("刷新未恢复等待状态: %+v err=%v", work, err)
	}
	answer := agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: 0, WaitingCallID: work.Waiting.ID, FormID: work.Form.ID, FormVersion: work.Form.Version,
		Answers: map[string]json.RawMessage{"color": json.RawMessage(`"蓝色"`)}}
	if _, err := restarted.ConversationWork(ctx, "u1", answer, "answer"); err == nil {
		t.Fatal("旧版本回答必须冲突")
	}
	answer.Version = work.Version
	answered, err := restarted.ConversationWork(ctx, "u1", answer, "answer")
	if err != nil || answered.Waiting == nil || answered.Waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("回答未原子消费: %+v err=%v", answered, err)
	}
	if answered.Waiting.Resume != nil {
		t.Fatal("普通读取不应泄露恢复载荷，需经恢复流程携带")
	}
	// 同答重复提交（携带旧版本）必须幂等返回，不推进版本、不重复唤醒。
	replay, err := restarted.ConversationWork(ctx, "u1", answer, "answer")
	if err != nil || replay.Version != answered.Version || replay.Form.State != "answered" {
		t.Fatalf("同答重复应可恢复: %+v err=%v", replay, err)
	}
	conflictAnswer := answer
	conflictAnswer.Answers = map[string]json.RawMessage{"color": json.RawMessage(`"红色"`)}
	if _, err := restarted.ConversationWork(ctx, "u1", conflictAnswer, "answer"); err == nil {
		t.Fatal("不同答案必须冲突")
	}
	waitFor(t, 5*time.Second, func() bool {
		run, ok, e := restarted.store.GetRun(ctx, testRunID)
		return e == nil && ok && run.Status == agentdto.RunStatusCompleted
	}, "回答后应自动恢复原 Run 并完成")
	call, foundCall, err := restarted.store.GetWaitingCallByForm(ctx, "u1", "p1", "c1", work.Form.ID)
	if err != nil || !foundCall || call.Status != agentdto.WaitingCallStatusResumed {
		t.Fatalf("等待调用未标记已恢复: %+v err=%v", call, err)
	}
	if len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatalf("恢复等待调用不得产生付费任务或画布写入: media=%d canvas=%d", len(media.requests), canvas.applyCount())
	}
	if loopbackBridge.calls.Load() != 1 {
		t.Fatalf("恢复后必须有且只有一次后续模型步消费阶段标识: calls=%d", loopbackBridge.calls.Load())
	}
	if latest, ok, e := restarted.store.LatestPiSessionByRun(ctx, testRunID); e != nil || !ok || latest.SessionJSONL == "" {
		t.Fatalf("恢复快照未持久化: %+v err=%v", latest, e)
	}
	events := eventsForRun(t, restarted, testRunID)
	var waitingInput, queued, resumed, completed bool
	for _, event := range events {
		switch event.Kind {
		case agentdto.EventRunStatus:
		case agentdto.EventWaitingCall:
			waitingInput = true
		case agentdto.EventRunCompleted:
			completed = true
		}
		if event.Kind == agentdto.EventRunStatus {
			if strings.Contains(event.PayloadJSON, `"waiting_input"`) {
				waitingInput = true
			}
			if strings.Contains(event.PayloadJSON, `"queued"`) && event.Sequence > 2 {
				queued = true
			}
			if strings.Contains(event.PayloadJSON, `"running"`) && event.Sequence > 2 {
				resumed = true
			}
		}
	}
	if !waitingInput || !queued || !resumed || !completed {
		t.Fatalf("事件缺失 waiting=%v queued=%v resumed=%v completed=%v", waitingInput, queued, resumed, completed)
	}
}

func TestCodexWaitingCallClaimCompleteAndReject(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := t.Context()
	scope := agentdto.WorkRequest{Project: "p1", Conversation: "c1"}
	proposal := agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: 0, Runtime: "external", Execution: "assistant-1", CallID: "codex-call-1",
		Fields: []agentdto.WorkField{{ID: "ok", Label: "确认", Kind: "single", Options: []string{"继续", "取消"}}},
	}
	form, err := svc.ConversationWork(ctx, "u1", proposal, "propose")
	if err != nil || form.Form == nil || form.Waiting == nil || form.Waiting.Runtime != "external" {
		t.Fatalf("Codex 等待调用未登记: %+v err=%v", form, err)
	}
	// 旧版本冲突
	stale := agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: 0, WaitingCallID: form.Waiting.ID, FormID: form.Form.ID, FormVersion: form.Form.Version, Reject: true, Reason: "不需要"}
	if _, err := svc.ConversationWork(ctx, "u1", stale, "answer"); err == nil {
		t.Fatal("旧版本拒绝必须冲突")
	}
	answer := agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: form.Version, WaitingCallID: form.Waiting.ID, FormID: form.Form.ID, FormVersion: form.Form.Version, Reject: true, Reason: "不需要"}
	rejected, err := svc.ConversationWork(ctx, "u1", answer, "answer")
	if err != nil || rejected.Form.State != "rejected" || rejected.Waiting == nil || rejected.Waiting.Status != agentdto.WaitingCallStatusReady || rejected.Waiting.Resume != nil {
		t.Fatalf("拒绝结果未保存: %+v err=%v", rejected, err)
	}
	// 同答重复
	replay, err := svc.ConversationWork(ctx, "u1", answer, "answer")
	if err != nil || replay.Version != rejected.Version {
		t.Fatalf("拒绝重复应幂等: %+v err=%v", replay, err)
	}
	read, err := svc.ConversationWork(ctx, "u1", scope, "read")
	if err != nil || read.Waiting == nil || !read.Waiting.CanResume || read.Waiting.Resume != nil {
		t.Fatalf("读取应显示可继续但不携带载荷: %+v err=%v", read, err)
	}
	claimReq := agentdto.WorkResumeRequest{Project: "p1", Conversation: "c1", WaitingCallID: form.Waiting.ID, Action: "claim"}
	claimed, err := svc.ResumeWorkWaiting(ctx, "u1", claimReq)
	if err != nil || claimed.Waiting == nil || claimed.Waiting.Resume == nil || !claimed.Waiting.Resume.Rejected || claimed.Waiting.Resume.Reason != "不需要" || claimed.Waiting.ResumeEpoch == 0 {
		t.Fatalf("领取恢复载荷失败: %+v err=%v", claimed, err)
	}
	// 双端同时领取只有一个拿到载荷。
	second, err := svc.ResumeWorkWaiting(ctx, "u1", claimReq)
	if err != nil || second.Waiting == nil || second.Waiting.Resume != nil {
		t.Fatalf("重复领取不应再次下发载荷: %+v err=%v", second, err)
	}
	complete := claimReq
	complete.Action = "complete"
	complete.ResumeEpoch = claimed.Waiting.ResumeEpoch
	done, err := svc.ResumeWorkWaiting(ctx, "u1", complete)
	if err != nil || done.Waiting == nil || done.Waiting.Status != agentdto.WaitingCallStatusResumed {
		t.Fatalf("完成恢复失败: %+v err=%v", done, err)
	}
	if len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatal("Codex 恢复等待调用不得创建任务或写画布")
	}
	read, err = svc.ConversationWork(ctx, "u1", scope, "read")
	if err != nil || read.Waiting != nil {
		t.Fatalf("已恢复等待不得继续作为活动交互返回: %+v err=%v", read, err)
	}
}

func TestAnswerRequiresWaitingCallAndRollsBackWithoutPartialFormState(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := t.Context()
	scope := agentdto.WorkRequest{Project: "p1", Conversation: "c1"}
	proposal := agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Runtime: "external", Execution: "assistant-atomic", CallID: "call-atomic",
		Fields: []agentdto.WorkField{{ID: "color", Label: "颜色", Kind: "single", Options: []string{"蓝色", "红色"}}},
	}
	form, err := svc.ConversationWork(ctx, "u1", proposal, "propose")
	if err != nil || form.Waiting == nil {
		t.Fatalf("propose: %+v %v", form, err)
	}
	validAnswers := map[string]json.RawMessage{"color": json.RawMessage(`"蓝色"`)}
	// 缺少等待调用标识、错误等待 ID 均不得留下已回答表单。
	for _, waitingID := range []string{"", "missing-waiting"} {
		_, err = svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
			Project: "p1", Conversation: "c1", Version: form.Version, WaitingCallID: waitingID,
			FormID: form.Form.ID, FormVersion: form.Form.Version, Answers: validAnswers,
		}, "answer")
		if err == nil {
			t.Fatalf("waitingCallId=%q 应被拒绝", waitingID)
		}
		read, readErr := svc.ConversationWork(ctx, "u1", scope, "read")
		if readErr != nil || read.Form.State != "waiting_input" || read.Waiting == nil || read.Waiting.Status != agentdto.WaitingCallStatusWaiting {
			t.Fatalf("失败回答不得留下半状态: %+v err=%v", read, readErr)
		}
	}
	answer := agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: form.Version, WaitingCallID: form.Waiting.ID,
		FormID: form.Form.ID, FormVersion: form.Form.Version, Answers: validAnswers,
	}
	answered, err := svc.ConversationWork(ctx, "u1", answer, "answer")
	if err != nil || answered.Form.State != "answered" || answered.Waiting == nil || answered.Waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("正确回答应消费等待: %+v err=%v", answered, err)
	}
	replay, err := svc.ConversationWork(ctx, "u1", answer, "answer")
	if err != nil || replay.Version != answered.Version || replay.Form.State != "answered" {
		t.Fatalf("同答重复应幂等: %+v err=%v", replay, err)
	}
	conflict := answer
	conflict.Answers = map[string]json.RawMessage{"color": json.RawMessage(`"红色"`)}
	if _, err = svc.ConversationWork(ctx, "u1", conflict, "answer"); err == nil {
		t.Fatal("已消费等待的异答案必须拒绝")
	}
	if len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatalf("表单回答不得创建付费任务或写画布: media=%d canvas=%d", len(media.requests), canvas.applyCount())
	}
	var resume agentdto.WorkResumePayload
	call, found, err := svc.store.GetWaitingCallByForm(ctx, "u1", "p1", "c1", form.Form.ID)
	if err != nil || !found || json.Unmarshal([]byte(call.ResumeJSON), &resume) != nil {
		t.Fatalf("恢复载荷缺失: %+v found=%v err=%v", call, found, err)
	}
	if resume.WorkVersion != answered.Version {
		t.Fatalf("恢复载荷应携带最新 workVersion: %+v want=%d", resume, answered.Version)
	}
}

func TestCancelWaitingRunCancelsWaitingCall(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "call-cancel", Name: "present_choices",
		Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"a","label":"A","kind":"text"}]}`)})
	if err != nil || resp.Details["waitingCallId"] == "" {
		t.Fatalf("等待调用创建失败: %+v err=%v", resp, err)
	}
	if _, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: 0}, "read"); err != nil {
		t.Fatal(err)
	}
	// 原进程收尾进入 waiting_input，随后用户取消。
	if err := svc.completeRun(testRunID, "owner-1", 1); err != nil {
		t.Fatal(err)
	}
	snapshot, err := svc.CancelRun(ctx, "u1", testRunID)
	if err != nil || snapshot.Status != agentdto.RunStatusCancelled {
		t.Fatalf("取消等待 Run 失败: %+v err=%v", snapshot, err)
	}
	work, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
	if err != nil {
		t.Fatal(err)
	}
	if work.Waiting != nil {
		t.Fatalf("取消后等待调用应关闭: %+v", work.Waiting)
	}
	var call agentmodel.WaitingCall
	if err := svc.store.DB().Where("run_id=?", testRunID).First(&call).Error; err != nil || call.Status != agentdto.WaitingCallStatusCancelled {
		t.Fatalf("等待调用状态=%s err=%v", call.Status, err)
	}
}

var _ = context.Background

func TestWaitingStagesAThenBAndOldScansDoNotAffectB(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true) // 只验证持久状态机与扫描，不启动真实运行时进程。
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	scope := agentdto.WorkRequest{Project: "p1", Conversation: "c1"}
	first, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "stage-a", Name: "present_choices",
		Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"color","label":"颜色","kind":"single","options":["蓝色","红色"]}]}`),
	})
	if err != nil || first.Details["waitingCallId"] == "" || !first.Terminate {
		t.Fatalf("阶段 A 登记失败: %+v err=%v", first, err)
	}
	if err := svc.completeRun(testRunID, "owner-1", 1); err != nil {
		t.Fatal(err)
	}
	work, err := svc.ConversationWork(ctx, "u1", scope, "read")
	if err != nil || work.Form == nil || work.Waiting == nil {
		t.Fatalf("读取 A 失败: %+v err=%v", work, err)
	}
	formA := *work.Form
	answered, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: work.Version, WaitingCallID: work.Waiting.ID, FormID: formA.ID, FormVersion: formA.Version,
		Answers: map[string]json.RawMessage{"color": json.RawMessage(`"蓝色"`)},
	}, "answer")
	if err != nil || answered.Waiting == nil || answered.Waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("回答 A 失败: %+v err=%v", answered, err)
	}
	callA, found, err := svc.store.GetWaitingCallByForm(ctx, "u1", "p1", "c1", formA.ID)
	if err != nil || !found {
		t.Fatalf("读取等待 A 失败: %v", err)
	}
	// 模拟新实例 epoch=3 领取 A 的恢复权并留下注入/消费证据。
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id=?", testRunID).Updates(map[string]any{
		"status": agentdto.RunStatusRunning, "lease_owner": "owner-3", "lease_epoch": 3, "lease_expires_at": time.Now().Add(time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if ok, err := svc.store.ClaimWaitingCallResume(ctx, callA.ID, callA.FormID, callA.FormVersion, 3, now); err != nil || !ok {
		t.Fatalf("领取 A 失败: ok=%v err=%v call=%+v", ok, err, callA)
	}
	if ok, err := svc.store.MarkWaitingCallInjected(ctx, callA.ID, callA.FormID, callA.FormVersion, 3, 1, now); err != nil || !ok {
		t.Fatalf("标记 A 注入失败: ok=%v err=%v", ok, err)
	}
	if ok, err := svc.store.MarkWaitingCallConsumed(ctx, callA.ID, callA.FormID, callA.FormVersion, 3, now); err != nil || !ok {
		t.Fatalf("标记 A 消费失败: ok=%v err=%v", ok, err)
	}
	if _, err := svc.withFencedRunTx(ctx, testRunID, "owner-3", 3, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		return map[string]any{"resume_waiting_call_id": callA.ID, "resume_epoch": int64(3)}, nil
	}); err != nil {
		t.Fatal(err)
	}
	// 同一 Run 立即登记阶段 B：确认已消费的 A 与登记 B 同事务。
	second, err := svc.HandleTool(ctx, agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-3", LeaseEpoch: 3}, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "stage-b", Name: "present_choices",
		Arguments: json.RawMessage(fmt.Sprintf(`{"workVersion":%d,"fields":[{"id":"size","label":"尺寸","kind":"single","options":["1:1","16:9"]}]}`, answered.Version)),
	})
	if err != nil || second.Details["waitingCallId"] == "" || second.Details["code"] != agentdto.ToolPendingWaitingInput {
		t.Fatalf("阶段 B 登记失败: %+v err=%v", second.Details, err)
	}
	callA, _, _ = svc.store.GetWaitingCallByForm(ctx, "u1", "p1", "c1", formA.ID)
	if callA.Status != agentdto.WaitingCallStatusResumed || callA.ResolvedAt == nil {
		t.Fatalf("A 未在登记 B 的同一事务收尾: %+v", callA)
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	if run.WaitingCallID != second.Details["waitingCallId"] || run.ResumeWaitingCallID != "" || run.ResumeEpoch != 0 {
		t.Fatalf("Run 指针未切换到 B 或未清除旧恢复: %+v", run)
	}
	callB, found, err := svc.store.GetWaitingCallByID(ctx, run.WaitingCallID)
	if err != nil || !found || callB.Status != agentdto.WaitingCallStatusWaiting || callB.FormID == formA.ID {
		t.Fatalf("B 等待记录异常: %+v found=%v err=%v", callB, found, err)
	}
	beforeVersion, beforeForm, beforeEpoch := callB.FormVersion, callB.FormID, callB.ResumeEpoch
	// 连续多次扫描旧 A：B 的版本、领取者与恢复次数不得变化。
	for i := 0; i < 4; i++ {
		svc.reconcileWaitingAfterAnswer(ctx)
	}
	callAAfter, _, _ := svc.store.GetWaitingCallByID(ctx, callA.ID)
	callBAfter, _, _ := svc.store.GetWaitingCallByID(ctx, callB.ID)
	if callAAfter.Status != agentdto.WaitingCallStatusResumed || callBAfter.FormVersion != beforeVersion || callBAfter.FormID != beforeForm || callBAfter.ResumeEpoch != beforeEpoch || callBAfter.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("旧扫描影响了 B: A=%+v B=%+v", callAAfter, callBAfter)
	}
	// 旧 A 阶段结果不能唤醒 B。
	if ok, err := svc.store.MarkWaitingCallReady(ctx, callA.ID, callA.FormID, callA.FormVersion, `{}`, time.Now().UTC()); err != nil || ok {
		t.Fatalf("已收尾的旧 A 不应再次 ready: ok=%v err=%v", ok, err)
	}
	// B 仍可正常回答并推进版本。
	workB, err := svc.ConversationWork(ctx, "u1", scope, "read")
	if err != nil || workB.Form == nil || workB.Form.ID != callB.FormID {
		t.Fatalf("读取 B 失败: %+v err=%v", workB, err)
	}
	answerB, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: workB.Version, WaitingCallID: callB.ID, FormID: workB.Form.ID, FormVersion: workB.Form.Version,
		Answers: map[string]json.RawMessage{"size": json.RawMessage(`"16:9"`)},
	}, "answer")
	if err != nil || answerB.Form.State != "answered" || answerB.Waiting == nil || answerB.Waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("B 无法正常回答: %+v err=%v", answerB, err)
	}
	if callBAfter.ResumeEpoch != 0 || callBAfter.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("B 状态异常: %+v", callBAfter)
	}
	callBReady, _, _ := svc.store.GetWaitingCallByID(ctx, callB.ID)
	if callBReady.Status != agentdto.WaitingCallStatusReady || callBReady.ResumeEpoch != 0 || callBReady.FormVersion != beforeVersion {
		t.Fatalf("B 状态未就绪: %+v", callBReady)
	}
}
