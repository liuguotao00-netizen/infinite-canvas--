package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	DefaultMaxProcesses = 8
	HardMaxProcesses    = 64
	DefaultNodeMemoryMB = 512
	DefaultQueueTimeout = 60 * time.Second
	DefaultKillGrace    = 5 * time.Second
)

// Config 是进程监督器配置，由 bootstrap 从应用配置注入。
type Config struct {
	NodeBinary    string
	RuntimeScript string
	MaxProcesses  int
	QueueTimeout  time.Duration
	NodeMemoryMB  int
	RunTempRoot   string
	OrphanTTL     time.Duration
	KillGrace     time.Duration
	Logger        *slog.Logger
}

// ModelConfig 是下发给 Node 虚拟 Provider 的模型信息。
type ModelConfig struct {
	Provider       string   `json:"provider"`
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Reasoning      bool     `json:"reasoning"`
	SupportsImages bool     `json:"supportsImages,omitempty"`
	ContextWindow  int      `json:"contextWindow,omitempty"`
	MaxTokens      int      `json:"maxTokens,omitempty"`
	ThinkingLevels []string `json:"thinkingLevels,omitempty"`
}

// ToolSpec 是下发给 Pi customTools 的工具定义。
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ResumeRequest 让已恢复的 Pi 会话直接携带等待调用的真实结果继续下一模型步，
// 不重新执行原始用户提示（resume.content 以 custom message 注入并触发新 turn）。
type ResumeRequest struct {
	CallID     string         `json:"callId"`
	CustomType string         `json:"customType,omitempty"`
	Content    string         `json:"content"`
	Details    map[string]any `json:"details,omitempty"`
}

// Request 是写入 Node stdin 的单个 JSON 请求。
type Request struct {
	ProtocolVersion int            `json:"protocolVersion"`
	RunID           string         `json:"runId"`
	ConversationID  string         `json:"conversationId,omitempty"`
	ProjectID       string         `json:"projectId,omitempty"`
	BridgeURL       string         `json:"bridgeUrl"`
	BearerToken     string         `json:"bearerToken"`
	Model           ModelConfig    `json:"model"`
	ThinkingLevel   string         `json:"thinkingLevel"`
	SystemPrompt    string         `json:"systemPrompt"`
	Prompt          string         `json:"prompt"`
	SessionJSONL    string         `json:"sessionJsonl,omitempty"`
	Tools           []ToolSpec     `json:"tools"`
	MaxSteps        int            `json:"maxSteps,omitempty"`
	TimeoutMS       int64          `json:"timeoutMs,omitempty"`
	Resume          *ResumeRequest `json:"resume,omitempty"`
}

// Session 抽象单次 Run 的运行时流式会话（本地 Node 子进程或远端 agent-runner HTTP 流）。
type Session interface {
	Events() <-chan NDJSONLine
	Wait() error
	Cancel()
	PID() int
}

// Runner 抽象 Agent 运行时调度器：生产环境对接独立 agent-runner HTTP 服务，本地开发未配远端时回退内嵌进程。
type Runner interface {
	StartSession(ctx context.Context, req Request) (Session, error)
	ActiveSession(runID string) (Session, bool)
	Shutdown()
}

// Process 是运行中的 Node 子进程句柄。
type Process struct {
	runID  string
	cmd    *exec.Cmd
	dir    *RunDir
	events chan NDJSONLine
	done   chan struct{}
	err    error
	once   sync.Once
	cancel context.CancelFunc
	exited atomic.Bool
	pid    int
}

func (p *Process) Events() <-chan NDJSONLine { return p.events }
func (p *Process) RunID() string             { return p.runID }
func (p *Process) PID() int                  { return p.pid }

// Wait 等待进程退出并返回退出错误。
func (p *Process) Wait() error {
	<-p.done
	return p.err
}

// Cancel 终止子进程：触发运行上下文取消，由监督循环统一在 cmd.Wait 之前发送 SIGTERM 并于宽限期后升级 SIGKILL。
func (p *Process) Cancel() {
	if p == nil {
		return
	}
	p.once.Do(func() {
		if p.cancel != nil {
			p.cancel()
		}
	})
}

// Manager 管理并发闸门与活跃进程注册表（单 Run 单进程）。
type Manager struct {
	cfg      Config
	sem      chan struct{}
	logger   *slog.Logger
	mu       sync.Mutex
	starting map[string]context.CancelFunc
	active   map[string]*Process
	started  int64
	errors   int64
}

func NewManager(cfg Config) *Manager {
	if strings.TrimSpace(cfg.NodeBinary) == "" {
		cfg.NodeBinary = "node"
	}
	if strings.TrimSpace(cfg.RuntimeScript) == "" {
		cfg.RuntimeScript = filepath.Join("agent-runtime", "pi", "agent-runtime.mjs")
	}
	if cfg.MaxProcesses <= 0 {
		cfg.MaxProcesses = DefaultMaxProcesses
	}
	if cfg.MaxProcesses > HardMaxProcesses {
		cfg.MaxProcesses = HardMaxProcesses
	}
	if cfg.QueueTimeout <= 0 {
		cfg.QueueTimeout = DefaultQueueTimeout
	}
	if cfg.NodeMemoryMB <= 0 {
		cfg.NodeMemoryMB = DefaultNodeMemoryMB
	}
	if cfg.KillGrace <= 0 {
		cfg.KillGrace = DefaultKillGrace
	}
	if cfg.OrphanTTL <= 0 {
		cfg.OrphanTTL = defaultOrphanTTL
	}
	cfg.RunTempRoot = resolveRunTempRoot(cfg.RunTempRoot)
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	manager := &Manager{
		cfg:      cfg,
		sem:      make(chan struct{}, cfg.MaxProcesses),
		logger:   cfg.Logger,
		starting: map[string]context.CancelFunc{},
		active:   map[string]*Process{},
	}
	// 启动期立即清扫上次异常退出遗留的孤儿运行目录，与远端 agent-runner 对齐。
	sweepOrphanRunDirs(cfg.RunTempRoot, cfg.OrphanTTL, time.Now(), nil, cfg.Logger)
	return manager
}

func (m *Manager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

func (m *Manager) ActiveProcess(runID string) (*Process, bool) {
	runID = strings.TrimSpace(runID)
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.active[runID]
	return p, ok
}

func (m *Manager) ActiveSession(runID string) (Session, bool) {
	p, ok := m.ActiveProcess(runID)
	if !ok {
		return nil, false
	}
	return p, true
}

func (m *Manager) StartSession(ctx context.Context, req Request) (Session, error) {
	return m.Start(ctx, req)
}

// Start 在并发闸门内启动单次 Run 的 Node 子进程。同一 Run 正在启动或运行中均返回错误。
func (m *Manager) Start(ctx context.Context, req Request) (*Process, error) {
	runID := strings.TrimSpace(req.RunID)
	if runID == "" {
		return nil, errors.New("runId 不能为空")
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("序列化 Node 运行时请求失败: %w", err)
	}
	payload := append(encoded, '\n')

	// 在持锁下先完成同 runID 占位，消除排队与 cmd.Start 期间的并发双启 TOCTOU。
	requestCtx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	if _, exists := m.active[runID]; exists {
		m.mu.Unlock()
		cancel()
		return nil, errors.New("同一 Run 已存在活跃 Node 进程")
	}
	if _, pending := m.starting[runID]; pending {
		m.mu.Unlock()
		cancel()
		return nil, errors.New("同一 Run 已存在活跃 Node 进程")
	}
	m.starting[runID] = cancel
	m.mu.Unlock()

	var (
		acquiredSem bool
		dir         *RunDir
		started     bool
	)
	defer func() {
		if started {
			return
		}
		cancel()
		if dir != nil {
			dir.Cleanup()
		}
		if acquiredSem {
			<-m.sem
		}
		m.mu.Lock()
		delete(m.starting, runID)
		m.mu.Unlock()
	}()

	// 并发闸门：等待空槽、请求/关闭取消或排队超时。
	queueTimer := time.NewTimer(m.cfg.QueueTimeout)
	defer queueTimer.Stop()
	select {
	case m.sem <- struct{}{}:
		acquiredSem = true
	case <-requestCtx.Done():
		return nil, requestCtx.Err()
	case <-queueTimer.C:
		return nil, errors.New("agent_runtime_queue_timeout")
	}
	if err := requestCtx.Err(); err != nil {
		return nil, err
	}

	dir, err = CreateRunDir(m.cfg.RunTempRoot, runID)
	if err != nil {
		return nil, err
	}
	scriptPath := m.cfg.RuntimeScript
	if !filepath.IsAbs(scriptPath) {
		if abs, absErr := filepath.Abs(scriptPath); absErr == nil {
			scriptPath = abs
		}
	}
	args := []string{fmt.Sprintf("--max-old-space-size=%d", m.cfg.NodeMemoryMB), scriptPath}
	cmd := exec.Command(m.cfg.NodeBinary, args...)
	cmd.Dir = dir.Work
	cmd.Env = whitelistEnv(dir)
	cmd.SysProcAttr = processGroupAttr()
	if err := requestCtx.Err(); err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		atomic.AddInt64(&m.errors, 1)
		return nil, fmt.Errorf("启动 Node 运行时失败: %w", err)
	}
	if err := dir.recordChildPID(cmd.Process.Pid); err != nil {
		m.logger.Warn("agent runtime record child pid failed", "run_id", runID, "node_pid", cmd.Process.Pid, "err", err)
	}
	atomic.AddInt64(&m.started, 1)

	proc := &Process{
		runID:  runID,
		cmd:    cmd,
		dir:    dir,
		events: make(chan NDJSONLine, 256),
		done:   make(chan struct{}),
		cancel: cancel,
		pid:    cmd.Process.Pid,
	}
	m.mu.Lock()
	delete(m.starting, runID)
	m.active[runID] = proc
	m.mu.Unlock()
	started = true

	go func() {
		// 先并发启动 stdout/stderr 消费者，确保所有输出读至 EOF 后再调用 cmd.Wait()，防止管道关闭截断末行 NDJSON。
		var (
			ioWG      sync.WaitGroup
			stdoutErr error
			stderrErr error
		)
		ioWG.Add(2)
		go func() {
			defer ioWG.Done()
			readErr := ReadNDJSON(stdout, func(line NDJSONLine) {
				// 优先把事件送入有界通道（避免丢弃 SIGTERM 收尾刷出的快照/终态），仅通道已满且已取消时放弃以防死锁。
				select {
				case proc.events <- line:
					return
				default:
				}
				select {
				case proc.events <- line:
				case <-requestCtx.Done():
				}
			})
			if readErr != nil {
				stdoutErr = readErr
				if requestCtx.Err() == nil {
					m.logger.Warn("agent runtime stdout read failed", "run_id", runID, "err", readErr)
				}
			}
		}()
		go func() {
			defer ioWG.Done()
			// 使用 bufio.Reader 单行截断 64KB 并排空至 EOF，永不因单行超长停读而阻塞子进程 stderr 写端。
			reader := bufio.NewReaderSize(stderr, 32*1024)
			for {
				raw, oversized, readErr := readBoundedLine(reader, maxStderrLineBytes)
				if readErr != nil && !errors.Is(readErr, io.EOF) {
					stderrErr = readErr
					if requestCtx.Err() == nil {
						m.logger.Warn("agent runtime stderr read failed", "run_id", runID, "node_pid", proc.pid, "err", readErr)
					}
					return
				}
				text := strings.TrimSpace(string(raw))
				if text != "" || oversized {
					m.logger.Warn("agent runtime stderr", "run_id", runID, "node_pid", proc.pid, "truncated", oversized, "line", truncateLine(text))
				}
				if errors.Is(readErr, io.EOF) {
					return
				}
			}
		}()
		ioDone := make(chan struct{})
		go func() {
			ioWG.Wait()
			close(ioDone)
		}()

		// 独立 goroutine 写入并关闭 stdin，避免阻塞取消监听，并校验写入与关闭错误。
		stdinErrCh := make(chan error, 1)
		go func() {
			var writeErr error
			if _, wErr := stdin.Write(payload); wErr != nil {
				writeErr = fmt.Errorf("写入 Node 运行时 stdin 失败: %w", wErr)
			}
			if cErr := stdin.Close(); cErr != nil && writeErr == nil {
				writeErr = fmt.Errorf("关闭 Node 运行时 stdin 失败: %w", cErr)
			}
			stdinErrCh <- writeErr
		}()

		var (
			graceTimer   *time.Timer
			graceCh      <-chan time.Time
			cancelCh     = requestCtx.Done()
			signaledTerm bool
			signaledKill bool
		)
		triggerTerm := func() {
			if signaledTerm {
				return
			}
			signaledTerm = true
			if !proc.exited.Load() {
				terminateProcess(cmd)
			}
			graceTimer = time.NewTimer(m.cfg.KillGrace)
			graceCh = graceTimer.C
		}
		triggerKill := func() {
			if signaledKill {
				return
			}
			signaledKill = true
			if !proc.exited.Load() {
				_ = killProcessGroup(cmd)
			}
		}

		// 阶段 1：等待 stdout/stderr 完整读完；若期间取消则先发 SIGTERM，宽限期后升级进程组 SIGKILL。
		for ioDone != nil {
			select {
			case <-ioDone:
				ioDone = nil
			case <-cancelCh:
				cancelCh = nil
				triggerTerm()
			case <-graceCh:
				graceCh = nil
				triggerKill()
			}
		}

		// 阶段 2：输出管道全部读完后再调用 cmd.Wait() 回收子进程，延续未完成的取消宽限期控制。
		waitCh := make(chan error, 1)
		go func() {
			wErr := cmd.Wait()
			proc.exited.Store(true)
			waitCh <- wErr
		}()

		var waitErr error
		for {
			select {
			case waitErr = <-waitCh:
				if graceTimer != nil {
					graceTimer.Stop()
				}
				goto waitCompleted
			case <-cancelCh:
				cancelCh = nil
				triggerTerm()
			case <-graceCh:
				graceCh = nil
				triggerKill()
			}
		}
	waitCompleted:
		close(proc.events)
		stdinErr := <-stdinErrCh
		if stdinErr != nil && requestCtx.Err() == nil {
			m.logger.Warn("agent runtime stdin write failed", "run_id", runID, "err", stdinErr)
		}
		if requestCtx.Err() == nil {
			switch {
			case waitErr != nil:
				proc.err = fmt.Errorf("Node 运行时异常退出: %w", waitErr)
				atomic.AddInt64(&m.errors, 1)
			case stdinErr != nil:
				proc.err = stdinErr
				atomic.AddInt64(&m.errors, 1)
			case stdoutErr != nil:
				proc.err = fmt.Errorf("读取 Node 运行时 stdout 失败: %w", stdoutErr)
				atomic.AddInt64(&m.errors, 1)
			case stderrErr != nil:
				proc.err = fmt.Errorf("读取 Node 运行时 stderr 失败: %w", stderrErr)
				atomic.AddInt64(&m.errors, 1)
			}
		}
		dir.Cleanup()
		m.mu.Lock()
		delete(m.active, runID)
		m.mu.Unlock()
		cancel()
		<-m.sem
		close(proc.done)
	}()
	return proc, nil
}

// terminateProcess 优先对子进程所属进程组（-pid）发送 SIGTERM，宽限期后由监督循环升级进程组 SIGKILL。
func terminateProcess(cmd *exec.Cmd) {
	terminateProcessGroup(cmd)
}

// whitelistEnv 只注入白名单环境，隔离 HOME/TMPDIR/AGENT_RUN_DIR/PI_AGENT_DIR 与外部凭据。
func whitelistEnv(dir *RunDir) []string {
	env := []string{
		"HOME=" + dir.Home,
		"TMPDIR=" + dir.Tmp,
		"TEMP=" + dir.Tmp,
		"TMP=" + dir.Tmp,
		"AGENT_RUN_DIR=" + dir.Root,
		"PI_OFFLINE=1",
		"PI_AGENT_DIR=" + dir.AgentDir,
		"NODE_ENV=production",
	}
	for _, key := range []string{"PATH", "LANG", "LC_ALL", "SYSTEMROOT"} {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	if os.Getenv("PATH") == "" {
		env = append(env, "PATH=/usr/local/bin:/usr/bin:/bin")
	}
	return env
}

func (m *Manager) Shutdown() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.starting))
	for _, cancel := range m.starting {
		cancels = append(cancels, cancel)
	}
	procs := make([]*Process, 0, len(m.active))
	for _, proc := range m.active {
		procs = append(procs, proc)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	for _, proc := range procs {
		proc.Cancel()
	}
}
