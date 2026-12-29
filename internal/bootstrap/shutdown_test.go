package bootstrap

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/bootstrap/agentadapters"
	agentapp "mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/handler/bridge"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/config"
)

type spyAgentCloser struct {
	mu       sync.Mutex
	order    *[]string
	called   bool
	timeout  time.Duration
	delegate func(time.Duration)
}

func (s *spyAgentCloser) Close(timeout time.Duration) {
	s.mu.Lock()
	s.called = true
	s.timeout = timeout
	if s.order != nil {
		*s.order = append(*s.order, "agent_close")
	}
	delegate := s.delegate
	s.mu.Unlock()
	if delegate != nil {
		delegate(timeout)
	}
}

// TestBootstrapShutdownClosesAgentService 回归 W4-05：
// 1) gracefulShutdown 必须调用 agentService.Close，并连带优雅关闭进程级单一共享 Bridge HTTP Server；
// 2) 关闭顺序满足 HTTP Shutdown → agentService.Close → worker lifecycle.Shutdown；
// 3) CanvasProjects 以指针装配后，CanvasAdapter 与外层共享全部 5 个回调，杜绝值拷贝遗漏。
func TestBootstrapShutdownClosesAgentService(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	_, bridgeServer, err := newAgentRuntime(config.Config{
		AgentBridgeListenAddr: "127.0.0.1:0",
		AgentBridgeHost:       "127.0.0.1",
	}, logger)
	if err != nil {
		t.Fatalf("newAgentRuntime failed: %v", err)
	}
	if err := bridgeServer.Start(); err != nil {
		t.Fatalf("start shared bridge server: %v", err)
	}
	bridgeURL := bridgeServer.URL()
	if bridgeURL == "" {
		t.Fatal("shared bridge server should expose listen URL after Start")
	}

	// 验证 CanvasDocumentService 先于 wireAgent 不可变构造，CanvasProjects 在 wireAgent 后一次性完整构造（零可变回填）。
	canvasDocs := canvasapp.CanvasDocumentService{
		Store:           store,
		OwnerKey:        canvasOwnerKey,
		RequireWritable: env.storage.RequireStorageWritableInTx,
	}
	agentService := wireAgentWithHealth(agentWiringDeps{
		Cfg:           config.Cfg,
		Store:         store,
		CanvasDocs:    canvasDocs,
		GenerationApp: env.generation,
		UsersApp:      env.users,
		ChannelsApp:   env.channels,
		SettingsApp:   env.settings,
		BridgePort:    bridgeServer,
		Logger:        logger,
	})
	canvasActivity := agentadapters.CanvasAgentActivityAdapter{Agent: agentService}
	projects := canvasapp.CanvasProjects{
		CanvasDocumentService: canvasDocs,
		AgentActivity:         canvasActivity.Activity,
		AgentBusy:             canvasActivity.Busy,
		AgentPurge: func(purgeCtx context.Context, tx *gorm.DB, ownerKey string, ids []string) error {
			return agentapp.PurgeProjectsInTx(purgeCtx, tx, ownerKey, ids)
		},
		ReleaseStorageResources:       env.storage.ReleaseUnreferencedResourcesTx,
		AfterStorageResourcesReleased: func(string) {},
	}

	adapter := agentadapters.CanvasAdapter{Documents: canvasDocs}
	if adapter.Documents.Store == nil || adapter.Documents.OwnerKey == nil || adapter.Documents.RequireWritable == nil {
		t.Fatal("CanvasDocumentService 应完整注入 CanvasAdapter")
	}
	if projects.AgentActivity == nil || projects.AgentBusy == nil ||
		projects.AgentPurge == nil || projects.ReleaseStorageResources == nil ||
		projects.AfterStorageResourcesReleased == nil {
		t.Fatal("CanvasProjects 一次性不可变构造后应包含全部 5 个生命周期回调")
	}
	if _, _, err := projects.AgentActivity(context.Background(), "owner-check", "canvas-check"); err != nil {
		t.Fatalf("AgentActivity 应可直接调用: %v", err)
	}
	if _, err := projects.AgentBusy(store, "owner-check", []string{"canvas-check"}); err != nil {
		t.Fatalf("AgentBusy 应可直接调用: %v", err)
	}

	// 验证共享 Bridge 当前可注册并响应，随后经 gracefulShutdown 自动关闭。
	var cancelled atomicBool
	token, _, err := bridgeServer.RegisterRunWithHandler(
		agentdto.RunLeaseFence{RunID: "run-shutdown-check", LeaseOwner: "inst-1", LeaseEpoch: 1},
		agentService,
		func() { cancelled.setTrue() },
	)
	if err != nil || token == "" || bridgeServer.ActiveSessionCount() != 1 {
		t.Fatalf("register run on shared bridge failed: token=%q count=%d err=%v", token, bridgeServer.ActiveSessionCount(), err)
	}

	var order []string
	var orderMu sync.Mutex
	lc := NewLifecycle(context.Background(), logger, nil)
	workerDone := make(chan struct{})
	lc.GoWorker("shutdown-order-observer", func(ctx context.Context) error {
		<-ctx.Done()
		orderMu.Lock()
		order = append(order, "worker_stop")
		orderMu.Unlock()
		close(workerDone)
		return nil
	})

	spy := &spyAgentCloser{
		order:    &order,
		delegate: agentService.Close,
	}
	srv := &http.Server{Handler: http.NewServeMux()}
	if err := gracefulShutdownWithBudgets(srv, lc, spy, nil, nil, defaultShutdownBudgets(5), logger, nil); err != nil {
		t.Fatalf("gracefulShutdownWithBudgets failed: %v", err)
	}
	<-workerDone

	if !spy.called || spy.timeout <= 0 {
		t.Fatalf("agentService.Close 未在 gracefulShutdown 中调用: called=%v timeout=%v", spy.called, spy.timeout)
	}
	if !cancelled.get() {
		t.Fatal("gracefulShutdown 关闭共享 Bridge 时必须取消残留会话")
	}
	if bridgeServer.ActiveSessionCount() != 0 {
		t.Fatalf("关闭后共享 Bridge 不应残留会话: %d", bridgeServer.ActiveSessionCount())
	}
	if _, _, err := bridgeServer.RegisterRunWithHandler(
		agentdto.RunLeaseFence{RunID: "run-after-close", LeaseOwner: "inst-1", LeaseEpoch: 1},
		agentService,
		nil,
	); err == nil {
		t.Fatal("关闭后的共享 Bridge 必须拒绝注册新 Run")
	}
	orderMu.Lock()
	defer orderMu.Unlock()
	if len(order) != 2 || order[0] != "agent_close" || order[1] != "worker_stop" {
		t.Fatalf("关停顺序错误: got=%v want=[agent_close worker_stop]", order)
	}
	// 确认 BridgeCloser 契约由 *bridge.Server 原生满足。
	var _ agentapp.BridgeCloser = (*bridge.Server)(nil)
	var _ func(ctx context.Context, ownerKey, canvasID string) (canvassvc.CanvasAgentActivityView, bool, error) = projects.AgentActivity
}

type atomicBool struct {
	mu sync.Mutex
	v  bool
}

func (b *atomicBool) setTrue() {
	b.mu.Lock()
	b.v = true
	b.mu.Unlock()
}

func (b *atomicBool) get() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.v
}
