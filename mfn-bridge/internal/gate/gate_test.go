package gate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"mfncanvas/bridge/internal/adapters"
	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/protocol"
)

func TestGateTrustEnvelopeThreeStateElevationAndReconcile(t *testing.T) {
	dir := t.TempDir()
	ragDir := t.TempDir()
	if err := adapters.SaveConfig(dir, adapters.Config{
		RAG: adapters.RAGConfig{Folders: []string{ragDir}},
	}); err != nil {
		t.Fatal(err)
	}
	l, err := ledger.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	// 验证账本物理文件名为 state.db
	if filepath.Base(l.Path()) != "state.db" {
		t.Fatalf("ledger file = %s, want state.db", l.Path())
	}
	if _, err := os.Stat(filepath.Join(dir, "state.db")); err != nil {
		t.Fatalf("state.db missing: %v", err)
	}

	var mu sync.Mutex
	var sent []struct {
		typ string
		val any
	}
	g := New(dir, l, "boot_1", "dmn_1", "test", func(msgType string, payload any) error {
		mu.Lock()
		sent = append(sent, struct {
			typ string
			val any
		}{msgType, payload})
		mu.Unlock()
		return nil
	})
	defer g.Shutdown()

	// 0) 远程 Shell 命令已被物理移除，绝不被允许
	if protocol.IsAllowedCommand("shell.exec") || protocol.IsAllowedCommand("shell.preset") {
		t.Fatal("remote shell commands must be permanently disallowed")
	}

	// 1) 测试 rag.ingest 默认需本地确认及 deny 分支
	denyArgs := json.RawMessage(`{"title":"拒绝写入","content":"测试拒绝"}`)
	denyOffer := protocol.JobOfferPayload{
		JobID:      "brj_deny",
		AttemptID:  "bra_deny",
		Command:    protocol.CmdRAGIngest,
		CallHash:   protocol.ComputeCallHash(protocol.CmdRAGIngest, 1, 1, denyArgs),
		TimeoutSec: 30,
		Arguments:  denyArgs,
	}
	denyRaw, _ := json.Marshal(denyOffer)
	if err := g.HandleOffer(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_deny", Type: protocol.MsgJobOffer, Payload: denyRaw}); err != nil {
		t.Fatal(err)
	}
	if ok, err := g.ResolveElevation("bra_deny", "deny"); err != nil || !ok {
		t.Fatalf("ResolveElevation deny failed: %v %v", ok, err)
	}
	if rec, err := l.GetAttempt("bra_deny"); err != nil || rec.ExecutionPhase != protocol.PhaseRejected {
		t.Fatalf("expected rejected attempt after deny, got %#v %v", rec, err)
	}

	// 2) 测试 allow_once 仅本次放行 rag.ingest（不递增 GrantRevision，但单次 override Hash 准许 StartPermit 执行）
	mu.Lock()
	sent = nil
	mu.Unlock()
	onceArgs := json.RawMessage(`{"title":"允许写入","content":"本地参考笔记正文"}`)
	onceOffer := protocol.JobOfferPayload{
		JobID:      "brj_once",
		AttemptID:  "bra_once",
		Command:    protocol.CmdRAGIngest,
		CallHash:   protocol.ComputeCallHash(protocol.CmdRAGIngest, 1, 1, onceArgs),
		TimeoutSec: 30,
		Arguments:  onceArgs,
	}
	onceRaw, _ := json.Marshal(onceOffer)
	if err := g.HandleOffer(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_once", Type: protocol.MsgJobOffer, Payload: onceRaw}); err != nil {
		t.Fatal(err)
	}
	// 同一 MessageID 幂等去重
	if err := g.HandleOffer(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_once", Type: protocol.MsgJobOffer, Payload: onceRaw}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	sentCount := len(sent)
	mu.Unlock()
	if sentCount != 1 {
		t.Fatalf("duplicate offer must not emit twice: %d", sentCount)
	}

	if ok, err := g.ResolveElevation("bra_once", "allow_once"); err != nil || !ok {
		t.Fatalf("ResolveElevation allow_once failed: %v %v", ok, err)
	}
	if grantAfterOnce, _ := l.LoadGrant(); grantAfterOnce.GrantRevision != 1 {
		t.Fatalf("allow_once must not increment grantRevision, got %d", grantAfterOnce.GrantRevision)
	}
	rec, err := l.GetAttempt("bra_once")
	if err != nil || rec.ExecutionPhase != protocol.PhasePrepared {
		t.Fatalf("expected prepared attempt after allow_once, got %#v %v", rec, err)
	}

	// 3) 派发 StartPermit 执行 rag.ingest 并验证回执落库与对账
	permitRaw, _ := json.Marshal(protocol.JobStartPermitPayload{
		JobID:         "brj_once",
		AttemptID:     "bra_once",
		PermitID:      "brp_1",
		PreparedNonce: rec.PreparedNonce,
		CallHash:      rec.CallHash,
		GrantRevision: rec.GrantRevision,
		StartNotAfter: time.Now().UTC().Add(30 * time.Second),
		TimeoutSec:    15,
	})
	if err := g.HandleStartPermit(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_2", Type: protocol.MsgJobStartPermit, Payload: permitRaw}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pending, _ := l.PendingReceipts()
		if len(pending) > 0 {
			if pending[0].Outcome != protocol.PhaseSucceeded {
				t.Fatalf("expected succeeded receipt, got %#v", pending[0])
			}
			snap, err := g.BuildReconcileSnapshot()
			if err != nil || len(snap.Attempts) == 0 {
				t.Fatalf("expected non-empty reconcile snapshot before ack: %#v %v", snap, err)
			}
			replayed, err := g.ReplayPendingReceipts()
			if err != nil || replayed != 1 {
				t.Fatalf("expected 1 replayed receipt, got %d %v", replayed, err)
			}
			ackRaw, _ := json.Marshal(protocol.ReceiptCommittedPayload{
				JobID:         "brj_once",
				AttemptID:     "bra_once",
				ReceiptDigest: pending[0].ReceiptDigest,
			})
			if err := g.HandleReceiptCommitted(protocol.Envelope{Payload: ackRaw}); err != nil {
				t.Fatal(err)
			}
			afterAck, _ := l.PendingReceipts()
			if len(afterAck) != 0 {
				t.Fatalf("expected 0 pending receipts after ack, got %d", len(afterAck))
			}
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	// 4) 测试 MCP allow_and_trust 将工具写入本地 MCP 白名单并递增 GrantRevision
	mcpArgs := json.RawMessage(`{"serverAlias":"local-tools","revision":1,"toolName":"export_scene"}`)
	mcpOffer := protocol.JobOfferPayload{
		JobID:      "brj_mcp",
		AttemptID:  "bra_mcp",
		Command:    protocol.CmdMCPCallTool,
		CallHash:   protocol.ComputeCallHash(protocol.CmdMCPCallTool, 1, 1, mcpArgs),
		TimeoutSec: 30,
		Arguments:  mcpArgs,
	}
	mcpRaw, _ := json.Marshal(mcpOffer)
	if err := g.HandleOffer(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_mcp", Type: protocol.MsgJobOffer, Payload: mcpRaw}); err != nil {
		t.Fatal(err)
	}
	if ok, err := g.ResolveElevation("bra_mcp", "allow_and_trust"); err != nil || !ok {
		t.Fatalf("ResolveElevation allow_and_trust failed: %v %v", ok, err)
	}
	grantAfterTrust, _ := l.LoadGrant()
	if grantAfterTrust.GrantRevision != 2 || len(grantAfterTrust.MCPServers) != 1 || grantAfterTrust.MCPServers[0].Alias != "local-tools" {
		t.Fatalf("expected MCP trust grant rev=2 with local-tools, got %+v", grantAfterTrust)
	}
}

func TestHandleOfferRedeliveryResendsPrepared(t *testing.T) {
	dir := t.TempDir()
	l, err := ledger.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	preparedCount := 0
	g := New(dir, l, "boot_1", "dmn_1", "test", func(msgType string, _ any) error {
		if msgType == protocol.MsgJobPrepared {
			preparedCount++
		}
		return nil
	})
	defer g.Shutdown()

	argsRaw := json.RawMessage(`{}`)
	offer := protocol.JobOfferPayload{
		JobID:      "brj_probe",
		AttemptID:  "bra_probe",
		Command:    protocol.CmdProbeSystem,
		CallHash:   protocol.ComputeCallHash(protocol.CmdProbeSystem, 1, 1, argsRaw),
		TimeoutSec: 30,
		Arguments:  argsRaw,
	}
	offerJSON, _ := json.Marshal(offer)
	env := protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_same_outbox_id", Type: protocol.MsgJobOffer, Payload: offerJSON}

	if err := g.HandleOffer(env); err != nil {
		t.Fatal(err)
	}
	if err := g.HandleOffer(env); err != nil {
		t.Fatal(err)
	}
	if preparedCount != 2 {
		t.Fatalf("expected redelivered offer to re-emit prepared (2), got %d", preparedCount)
	}
}

func TestGateProbeToReadyAndPausePolicy(t *testing.T) {
	dir := t.TempDir()
	l, err := ledger.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	comfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/system_stats" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer comfySrv.Close()

	ragDir := t.TempDir()
	jyDir := t.TempDir()
	cfg := adapters.Config{
		ComfyUI:  adapters.ComfyUIConfig{Endpoint: comfySrv.URL, Paused: false},
		Jianying: adapters.JianyingConfig{DraftsDir: jyDir, Paused: false},
		RAG:      adapters.RAGConfig{Folders: []string{ragDir}, Paused: false},
	}
	if err := adapters.SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}

	g := New(dir, l, "boot_1", "dmn_1", "test", func(string, any) error { return nil })
	defer g.Shutdown()
	grant, _ := l.LoadGrant()

	// 未暂停且探测就绪：三类只读/确定性创作能力直接放行
	for _, cmd := range []string{protocol.CmdComfyUIRun, protocol.CmdJianyingCreateDraft, protocol.CmdRAGSearch} {
		reason, detail := g.evaluateEnvelope(grant, protocol.JobOfferPayload{Command: cmd})
		if reason != "" {
			t.Fatalf("expected %s to be allowed when ready, got reason=%q detail=%q", cmd, reason, detail)
		}
	}
	// rag.ingest 默认需本地用户确认
	if reason, _ := g.evaluateEnvelope(grant, protocol.JobOfferPayload{Command: protocol.CmdRAGIngest}); reason != protocol.ReasonDeniedByLocalPolicy {
		t.Fatalf("expected rag.ingest to require local confirmation, got %q", reason)
	}

	// 设为 Paused 后应拦截为 adapter_disabled
	cfg.ComfyUI.Paused = true
	cfg.Jianying.Paused = true
	cfg.RAG.Paused = true
	if err := adapters.SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{protocol.CmdComfyUIRun, protocol.CmdJianyingCreateDraft, protocol.CmdRAGSearch, protocol.CmdRAGIngest} {
		reason, _ := g.evaluateEnvelope(grant, protocol.JobOfferPayload{Command: cmd})
		if reason != protocol.ReasonAdapterDisabled {
			t.Fatalf("expected %s to be blocked with %s when paused, got %q", cmd, protocol.ReasonAdapterDisabled, reason)
		}
	}
}
