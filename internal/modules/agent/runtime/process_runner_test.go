package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeFakeNode(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-node.mjs")
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return script
}

func newTestManager(script string, maxProcs int, queueTimeout time.Duration) *Manager {
	return NewManager(Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: maxProcs,
		QueueTimeout: queueTimeout, NodeMemoryMB: 128, RunTempRoot: filepath.Join(os.TempDir(), "mfncanvas-agent-runtime-test"),
	})
}

func TestProcessRunnerStdinNDJSONEnvIsolationAndCleanup(t *testing.T) {
	if DefaultKillGrace != 5*time.Second {
		t.Fatalf("DefaultKillGrace = %v, want 5s", DefaultKillGrace)
	}
	script := writeFakeNode(t, `
let input = "";
for await (const chunk of process.stdin) input += chunk;
const req = JSON.parse(input);
process.stdout.write(JSON.stringify({ type: "ready", pid: process.pid }) + "\n");
process.stdout.write(JSON.stringify({ type: "pi_event", event: { runId: req.runId, home: process.env.HOME, tmp: process.env.TMPDIR, runDir: process.env.AGENT_RUN_DIR, agentDir: process.env.PI_AGENT_DIR, offline: process.env.PI_OFFLINE } }) + "\n");
process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
`)
	manager := newTestManager(script, 2, time.Second)
	proc, err := manager.Start(context.Background(), Request{RunID: "run-runner-1", BridgeURL: "http://127.0.0.1:1", BearerToken: "t", Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	var lines []NDJSONLine
	for line := range proc.Events() {
		lines = append(lines, line)
	}
	if err := proc.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if len(lines) < 3 || lines[0].Type != "ready" || lines[1].Type != "pi_event" || lines[2].Type != "settled" {
		t.Fatalf("unexpected lines: %+v", lines)
	}
	event := string(lines[1].Event)
	if !strings.Contains(event, `"runId":"run-runner-1"`) || !strings.Contains(event, `"offline":"1"`) {
		t.Fatalf("stdin/env contract failed: %s", event)
	}
	// 隔离目录应位于 temp root 下，统一注入 AGENT_RUN_DIR 与 PI_AGENT_DIR=<dir>/agent，并在退出后清理。
	var payload struct {
		Home     string `json:"home"`
		Tmp      string `json:"tmp"`
		RunDir   string `json:"runDir"`
		AgentDir string `json:"agentDir"`
	}
	if err := jsonUnmarshal(lines[1].Event, &payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload.Home, "agent-run-") || !strings.Contains(payload.Tmp, "agent-run-") {
		t.Fatalf("HOME/TMPDIR 未隔离到 run 临时目录: %+v", payload)
	}
	if payload.RunDir == "" || payload.AgentDir != filepath.Join(payload.RunDir, "agent") {
		t.Fatalf("AGENT_RUN_DIR/PI_AGENT_DIR 语义未对齐: %+v", payload)
	}
	if _, err := os.Stat(payload.Home); !os.IsNotExist(err) {
		t.Fatalf("run 临时目录应在进程退出后清理: %v", err)
	}
	if manager.ActiveCount() != 0 {
		t.Fatalf("active processes should be 0, got %d", manager.ActiveCount())
	}
}

func TestProcessRunnerCancelAndQueueGate(t *testing.T) {
	slowScript := writeFakeNode(t, `
let input = "";
for await (const chunk of process.stdin) input += chunk;
process.stdout.write(JSON.stringify({ type: "ready" }) + "\n");
setTimeout(() => process.exit(0), 60000);
`)
	manager := newTestManager(slowScript, 1, 150*time.Millisecond)
	defer manager.Shutdown()
	proc, err := manager.Start(context.Background(), Request{RunID: "run-slow", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-proc.Events():
		if line.Type != "ready" {
			t.Fatalf("expected ready, got %+v", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting ready")
	}
	started := time.Now()
	if _, err := manager.Start(context.Background(), Request{RunID: "run-queued", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"}); err == nil || !strings.Contains(err.Error(), "queue_timeout") {
		t.Fatalf("expected queue timeout, got %v", err)
	}
	if time.Since(started) < 100*time.Millisecond {
		t.Fatal("queue timeout returned too early")
	}
	proc.Cancel()
	done := make(chan error, 1)
	go func() { done <- proc.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not kill process in time")
	}
	if manager.ActiveCount() != 0 {
		t.Fatalf("active count should be 0 after cancel")
	}
}

func TestCreateRunDirPermissionsAndCleanup(t *testing.T) {
	root := filepath.Join(t.TempDir(), "runs")
	dir, err := CreateRunDir(root, "run/weird id")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir.Root)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("run dir permissions should be 0700, got %o", info.Mode().Perm())
	}
	if filepath.Base(dir.AgentDir) != "agent" {
		t.Fatalf("AgentDir should end with /agent, got %s", dir.AgentDir)
	}
	for _, sub := range []string{dir.Work, dir.Home, dir.Tmp, dir.AgentDir} {
		if stat, statErr := os.Stat(sub); statErr != nil || !stat.IsDir() {
			t.Fatalf("missing isolated subdir %s: %v", sub, statErr)
		}
	}
	markerPath := filepath.Join(dir.Root, runMarkerFileName)
	markerStat, err := os.Lstat(markerPath)
	if err != nil {
		t.Fatalf("missing .agent-run.json marker: %v", err)
	}
	if markerStat.Mode().Perm() != 0o600 {
		t.Fatalf("marker permissions = %o, want 0600", markerStat.Mode().Perm())
	}
	if err := dir.recordChildPID(12345); err != nil {
		t.Fatalf("recordChildPID: %v", err)
	}
	markerData, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatal(err)
	}
	var marker runDirMarker
	if err := jsonUnmarshal(markerData, &marker); err != nil {
		t.Fatal(err)
	}
	if marker.Version != 1 || marker.ParentPID != os.Getpid() || marker.ChildPID != 12345 || marker.CreatedAt <= 0 {
		t.Fatalf("unexpected marker: %+v", marker)
	}
	dir.Cleanup()
	if _, err := os.Stat(dir.Root); !os.IsNotExist(err) {
		t.Fatalf("cleanup should remove run dir: %v", err)
	}

	// 拒绝权限过宽（group/other 可写）与符号链接根目录。
	wideRoot := filepath.Join(t.TempDir(), "wide")
	if err := os.MkdirAll(wideRoot, 0o775); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wideRoot, 0o775); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateRunDir(wideRoot, "run-wide"); err == nil {
		t.Fatal("expected group-writable root to be rejected")
	}

	// 验证 Go t.TempDir()（私有 0700 父目录下的 0755 子目录）可安全收紧为 0700 并正常使用。
	goTempRoot := t.TempDir()
	tightDir, err := CreateRunDir(goTempRoot, "run-tighten")
	if err != nil {
		t.Fatalf("expected t.TempDir() under private parent to succeed: %v", err)
	}
	tightDir.Cleanup()
	if tightenedStat, statErr := os.Lstat(goTempRoot); statErr != nil || tightenedStat.Mode().Perm() != 0o700 {
		t.Fatalf("expected t.TempDir() tightened to 0700, stat=%v err=%v", tightenedStat, statErr)
	}

	linkRoot := filepath.Join(t.TempDir(), "link-root")
	if err := os.Symlink(root, linkRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateRunDir(linkRoot, "run-symlink"); err == nil {
		t.Fatal("expected symlink root to be rejected")
	}
}

func TestNewManagerStartupSweepsOrphanRunDirs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "runs")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. 父子进程均已不存在的孤儿目录应立即清理。
	deadDir := filepath.Join(root, "agent-run-dead123")
	if err := os.MkdirAll(deadDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeRunMarkerExclusive(filepath.Join(deadDir, runMarkerFileName), runDirMarker{
		Version: 1, ParentPID: 99999999, ChildPID: 99999998, CreatedAt: time.Now().Add(-time.Second).UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}

	// 2. 存活进程（当前进程模拟）目录应保留。
	liveDir := filepath.Join(root, "agent-run-live123")
	if err := os.MkdirAll(liveDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeRunMarkerExclusive(filepath.Join(liveDir, runMarkerFileName), runDirMarker{
		Version: 1, ParentPID: os.Getpid(), ChildPID: os.Getpid(), CreatedAt: time.Now().Add(-time.Second).UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}

	// 3. 缺标记且超过 orphanTTL 的残留目录应清理；未超 TTL 的新无标记目录应保留防误删。
	staleNoMarker := filepath.Join(root, "agent-run-stale-nomarker")
	if err := os.MkdirAll(staleNoMarker, 0o700); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(staleNoMarker, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	freshNoMarker := filepath.Join(root, "agent-run-fresh-nomarker")
	if err := os.MkdirAll(freshNoMarker, 0o700); err != nil {
		t.Fatal(err)
	}

	_ = NewManager(Config{
		NodeBinary:    "node",
		RuntimeScript: writeFakeNode(t, `process.exit(0);`),
		RunTempRoot:   root,
		OrphanTTL:     time.Hour,
	})

	if _, err := os.Stat(deadDir); !os.IsNotExist(err) {
		t.Fatalf("dead orphan dir should be removed, err=%v", err)
	}
	if _, err := os.Stat(staleNoMarker); !os.IsNotExist(err) {
		t.Fatalf("stale no-marker dir should be removed, err=%v", err)
	}
	if _, err := os.Stat(liveDir); err != nil {
		t.Fatalf("live dir must be preserved: %v", err)
	}
	if _, err := os.Stat(freshNoMarker); err != nil {
		t.Fatalf("fresh no-marker dir must be preserved: %v", err)
	}
}

func TestProcessRunnerReadsAllNDJSONBeforeWait(t *testing.T) {
	// 连续突发写入大量 NDJSON 与末行大快照、settled 后立即退出，验证 cmd.Wait 绝不早于 stdout 读完而截断末行。
	script := writeFakeNode(t, `
import fs from "node:fs";
let input = "";
for await (const chunk of process.stdin) input += chunk;
const req = JSON.parse(input);
const writeAll = (text) => {
  const buf = Buffer.from(text, "utf8");
  let offset = 0;
  while (offset < buf.length) {
    try {
      offset += fs.writeSync(1, buf, offset, buf.length - offset);
    } catch (err) {
      if (err && err.code === "EAGAIN") continue;
      throw err;
    }
  }
};
for (let i = 0; i < 120; i++) {
  writeAll(JSON.stringify({ type: "pi_event", event: { seq: i, runId: req.runId } }) + "\n");
}
const bigSnapshot = "s".repeat(128 * 1024);
writeAll(JSON.stringify({ type: "session_snapshot", sessionJsonl: bigSnapshot }) + "\n");
writeAll(JSON.stringify({ type: "settled", aborted: false }) + "\n");
process.exit(0);
`)
	manager := newTestManager(script, 4, 2*time.Second)
	defer manager.Shutdown()

	for round := 0; round < 5; round++ {
		proc, err := manager.Start(context.Background(), Request{
			RunID:       fmt.Sprintf("run-ndjson-%d", round),
			BridgeURL:   "http://127.0.0.1:1",
			BearerToken: "t",
		})
		if err != nil {
			t.Fatalf("round %d start failed: %v", round, err)
		}
		var lines []NDJSONLine
		for line := range proc.Events() {
			lines = append(lines, line)
		}
		if err := proc.Wait(); err != nil {
			t.Fatalf("round %d wait failed: %v", round, err)
		}
		if len(lines) != 122 {
			t.Fatalf("round %d expected 122 NDJSON lines without truncation, got %d", round, len(lines))
		}
		if lines[120].Type != "session_snapshot" || len(lines[120].SessionJSONL) != 128*1024 {
			t.Fatalf("round %d snapshot line truncated: type=%s len=%d", round, lines[120].Type, len(lines[120].SessionJSONL))
		}
		if lines[121].Type != "settled" {
			t.Fatalf("round %d trailing settled line missing, got %+v", round, lines[121])
		}
	}
	if manager.ActiveCount() != 0 {
		t.Fatalf("expected 0 active processes, got %d", manager.ActiveCount())
	}
}

func TestProcessRunnerPreventsConcurrentDuplicateStart(t *testing.T) {
	// 场景 1：槽位满载排队期间并发同 runID 请求必须仅放行一个，杜绝 TOCTOU 双启。
	script := writeFakeNode(t, `
let input = "";
for await (const chunk of process.stdin) input += chunk;
const req = JSON.parse(input);
process.stdout.write(JSON.stringify({ type: "ready", runId: req.runId }) + "\n");
if (req.runId === "run-holder") {
  setTimeout(() => process.exit(0), 60000);
} else {
  process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
}
`)
	manager := NewManager(Config{
		NodeBinary:    "node",
		RuntimeScript: script,
		MaxProcesses:  1,
		QueueTimeout:  3 * time.Second,
		NodeMemoryMB:  128,
		RunTempRoot:   filepath.Join(t.TempDir(), "runs"),
		KillGrace:     500 * time.Millisecond,
	})
	defer manager.Shutdown()

	holder, err := manager.Start(context.Background(), Request{RunID: "run-holder", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"})
	if err != nil {
		t.Fatalf("start holder: %v", err)
	}
	select {
	case <-holder.Events():
	case <-time.After(5 * time.Second):
		t.Fatal("holder did not emit ready")
	}

	const competitors = 6
	type startResult struct {
		proc *Process
		err  error
	}
	results := make(chan startResult, competitors)
	var wg sync.WaitGroup
	for i := 0; i < competitors; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, startErr := manager.Start(context.Background(), Request{RunID: "run-dup", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"})
			results <- startResult{proc: p, err: startErr}
		}()
	}

	// 稍微等待所有竞争者撞锁后再释放 holder，使首个竞争者完成启动。
	time.Sleep(120 * time.Millisecond)
	holder.Cancel()
	_ = holder.Wait()

	wg.Wait()
	close(results)

	succeeded := 0
	rejected := 0
	var winner *Process
	for res := range results {
		if res.err == nil {
			succeeded++
			winner = res.proc
		} else if strings.Contains(res.err.Error(), "同一 Run 已存在活跃 Node 进程") {
			rejected++
		} else {
			t.Fatalf("unexpected start error: %v", res.err)
		}
	}
	if succeeded != 1 || rejected != competitors-1 {
		t.Fatalf("expected exactly 1 winner and %d duplicates rejected, got succeeded=%d rejected=%d", competitors-1, succeeded, rejected)
	}
	for range winner.Events() {
	}
	if err := winner.Wait(); err != nil {
		t.Fatalf("winner wait failed: %v", err)
	}

	// 场景 2：启动阶段失败（已取消 ctx）必须干净回滚占位，同 runID 后续可重入启动。
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := manager.Start(canceledCtx, Request{RunID: "run-rollback", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"}); err == nil {
		t.Fatal("expected canceled context start to fail")
	}
	retried, err := manager.Start(context.Background(), Request{RunID: "run-rollback", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"})
	if err != nil {
		t.Fatalf("expected rollback to allow retry start, got %v", err)
	}
	for range retried.Events() {
	}
	if err := retried.Wait(); err != nil {
		t.Fatalf("retried wait failed: %v", err)
	}
	if manager.ActiveCount() != 0 {
		t.Fatalf("expected 0 active processes, got %d", manager.ActiveCount())
	}
}

func TestProcessRunnerCancelSendsSIGTERMAndEscalatesToSIGKILL(t *testing.T) {
	t.Run("parent_ctx_cancel_sends_SIGTERM_without_waiting_kill_grace", func(t *testing.T) {
		script := writeFakeNode(t, `
import fs from "node:fs";
let input = "";
for await (const chunk of process.stdin) input += chunk;
process.on("SIGTERM", () => {
  fs.writeSync(1, JSON.stringify({ type: "log", message: "received_sigterm" }) + "\n");
  process.exit(0);
});
process.stdout.write(JSON.stringify({ type: "ready" }) + "\n");
setInterval(() => {}, 1000);
`)
		manager := NewManager(Config{
			NodeBinary:    "node",
			RuntimeScript: script,
			MaxProcesses:  2,
			QueueTimeout:  time.Second,
			NodeMemoryMB:  128,
			RunTempRoot:   filepath.Join(t.TempDir(), "runs"),
			KillGrace:     4 * time.Second,
		})
		defer manager.Shutdown()

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		proc, err := manager.Start(ctx, Request{RunID: "run-sigterm", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case line := <-proc.Events():
			if line.Type != "ready" {
				t.Fatalf("expected ready, got %+v", line)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting ready")
		}

		// 只取消父 ctx（不调 proc.Cancel()），必须立刻向子进程发 SIGTERM，而非干等 4s KillGrace。
		canceledAt := time.Now()
		cancel()
		var gotSigterm bool
		for line := range proc.Events() {
			if line.Type == "log" && line.Message == "received_sigterm" {
				gotSigterm = true
			}
		}
		_ = proc.Wait()
		elapsed := time.Since(canceledAt)
		if !gotSigterm {
			t.Fatal("expected child process to receive SIGTERM on parent ctx cancel")
		}
		if elapsed >= 2*time.Second {
			t.Fatalf("expected graceful SIGTERM exit well before 4s KillGrace, took %v", elapsed)
		}
		if manager.ActiveCount() != 0 {
			t.Fatalf("expected 0 active processes, got %d", manager.ActiveCount())
		}
	})

	t.Run("ignores_SIGTERM_escalates_to_SIGKILL_after_grace", func(t *testing.T) {
		script := writeFakeNode(t, `
let input = "";
for await (const chunk of process.stdin) input += chunk;
process.on("SIGTERM", () => { /* 故意忽略 SIGTERM 验证宽限期后升级 SIGKILL */ });
process.stdout.write(JSON.stringify({ type: "ready" }) + "\n");
setInterval(() => {}, 1000);
`)
		manager := NewManager(Config{
			NodeBinary:    "node",
			RuntimeScript: script,
			MaxProcesses:  2,
			QueueTimeout:  time.Second,
			NodeMemoryMB:  128,
			RunTempRoot:   filepath.Join(t.TempDir(), "runs"),
			KillGrace:     200 * time.Millisecond,
		})
		defer manager.Shutdown()

		proc, err := manager.Start(context.Background(), Request{RunID: "run-sigkill", BridgeURL: "http://127.0.0.1:1", BearerToken: "t"})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case line := <-proc.Events():
			if line.Type != "ready" {
				t.Fatalf("expected ready, got %+v", line)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting ready")
		}

		canceledAt := time.Now()
		proc.Cancel()
		done := make(chan struct{})
		go func() {
			for range proc.Events() {
			}
			_ = proc.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("process ignoring SIGTERM was not force-killed after KillGrace")
		}
		elapsed := time.Since(canceledAt)
		if elapsed < 150*time.Millisecond {
			t.Fatalf("expected escalation to wait KillGrace (~200ms), exited too early in %v", elapsed)
		}
		if manager.ActiveCount() != 0 {
			t.Fatalf("expected 0 active processes, got %d", manager.ActiveCount())
		}
	})
}

func TestProcessRunnerRejectsUnserializableRequest(t *testing.T) {
	manager := newTestManager(writeFakeNode(t, `process.exit(0);`), 1, time.Second)
	defer manager.Shutdown()
	badReq := Request{
		RunID: "run-bad-json",
		Tools: []ToolSpec{{Name: "broken", Parameters: map[string]any{"fn": func() {}}}},
	}
	if _, err := manager.Start(context.Background(), badReq); err == nil || !strings.Contains(err.Error(), "序列化") {
		t.Fatalf("expected marshal error, got %v", err)
	}
	if manager.ActiveCount() != 0 {
		t.Fatalf("expected 0 active processes, got %d", manager.ActiveCount())
	}
}

func TestReadNDJSONOversizedLineContinuesDraining(t *testing.T) {
	input := strings.Join([]string{
		`{"type":"ready"}`,
		`{"type":"pi_event","data":"` + strings.Repeat("x", 4096) + `"}`,
		`{"type":"settled","aborted":false}`,
	}, "\n") + "\n"

	var lines []NDJSONLine
	if err := readNDJSONWithLimit(strings.NewReader(input), 1024, func(line NDJSONLine) {
		lines = append(lines, line)
	}); err != nil {
		t.Fatalf("readNDJSONWithLimit returned error: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines (ready, protocol_error, settled), got %d: %+v", len(lines), lines)
	}
	if lines[0].Type != "ready" {
		t.Fatalf("line 0 = %+v, want ready", lines[0])
	}
	if lines[1].Type != "protocol_error" || !strings.Contains(lines[1].Message, "exceeds limit") {
		t.Fatalf("line 1 = %+v, want oversized protocol_error", lines[1])
	}
	if lines[2].Type != "settled" {
		t.Fatalf("line 2 = %+v, want settled", lines[2])
	}
}

func TestProcessRunnerHugeStderrDrainedWithoutDeadlock(t *testing.T) {
	// 子进程向 stderr 写入超过 512KB 无换行大行后再写 stdout 并退出，验证 64KB 截断排空永不死锁。
	script := writeFakeNode(t, `
let input = "";
for await (const chunk of process.stdin) input += chunk;
process.stderr.write("E".repeat(512 * 1024) + "\nsecond-line\n");
process.stdout.write(JSON.stringify({ type: "ready" }) + "\n");
process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
`)
	manager := newTestManager(script, 2, 2*time.Second)
	defer manager.Shutdown()

	proc, err := manager.Start(context.Background(), Request{
		RunID:       "run-huge-stderr",
		BridgeURL:   "http://127.0.0.1:1",
		BearerToken: "t",
	})
	if err != nil {
		t.Fatal(err)
	}
	var lines []NDJSONLine
	for line := range proc.Events() {
		lines = append(lines, line)
	}
	if err := proc.Wait(); err != nil {
		t.Fatalf("wait failed: %v", err)
	}
	if len(lines) != 2 || lines[0].Type != "ready" || lines[1].Type != "settled" {
		t.Fatalf("unexpected lines: %+v", lines)
	}
}

func TestKillProcessGroupNilSafe(t *testing.T) {
	if err := killProcessGroup(nil); err != nil {
		t.Fatalf("killProcessGroup(nil) = %v, want nil", err)
	}
}
