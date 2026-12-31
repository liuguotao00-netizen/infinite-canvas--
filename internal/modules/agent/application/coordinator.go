package application

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	"mfncanvas/internal/modules/agent/application/mediainspect"
	"mfncanvas/internal/modules/agent/application/memory"
	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/prompting"
	"mfncanvas/internal/modules/agent/application/tools"
	"mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

// Service 是 Agent 编排应用服务：独占事务、租约 fence、幂等、事件写入+广播与恢复流程。
type Service struct {
	store         *repository.Store
	ports         Ports
	cfg           Config
	logger        *slog.Logger
	metrics       *observability.Metrics
	broker        *EventBroker
	registry      *tools.Registry
	memory        *memory.Service
	paymentSvc    *payment.Service
	waitingEng    *waiting.Engine
	mediaWaiters  *waiting.MediaWaiterPool
	mediaBatch    *mediabatch.Service
	videoAnalyzer *mediainspect.VideoAnalyzer
	imagePreparer *mediainspect.ImagePreparer
	promptBuilder *prompting.Builder
	counter       agentservice.TokenCounter

	rootCtx     context.Context
	rootCancel  context.CancelFunc
	lifecycleMu sync.Mutex
	closing     bool
	wg          sync.WaitGroup
	closed      atomic.Bool

	sessionsMu        sync.Mutex
	sessions          map[string]*runSession
	pendingReschedule map[string]bool

	// 恢复 worker 有界异步并发重放控制：防止单个慢审批重放（最长 5 分钟）阻塞恢复主循环。
	replaySem        chan struct{}
	replayingMu      sync.Mutex
	replayingIntents map[string]struct{}
}

// runSession 持有单个 Run 在本实例内的全部进程内状态；生命周期严格绑定 executeRun 执行期间。
type runSession struct {
	readCache  *agentservice.ReadCache
	tokenCache *agentservice.TokenCountCache
}

func NewService(db *gorm.DB, ports Ports, cfg Config, logger *slog.Logger, metrics *observability.Metrics) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	cfg = normalizeConfig(cfg)
	rootCtx, rootCancel := context.WithCancel(context.Background())
	store := repository.New(db)
	var canvasAccess agentdto.CanvasAccessPort
	if access, ok := ports.Workspace.Canvas.(agentdto.CanvasAccessPort); ok {
		canvasAccess = access
	}
	memoryService := memory.New(memoryStoreAdapter{Store: store}, logger, metrics, canvasAccess)
	counter := ports.Execution.TokenCounter
	if counter == nil {
		counter = agentservice.HeuristicTokenCounter{}
	}
	broker := ports.Runtime.Broker
	if broker == nil {
		broker = NewEventBroker()
	}
	videoAnalyzer := &mediainspect.VideoAnalyzer{
		Canvas:    ports.Workspace.Canvas,
		Catalog:   ports.Media.Catalog,
		Video:     ports.Workspace.Video,
		ModelStep: ports.Execution.ModelStep,
		Usage:     ports.Media.Usage,
	}
	imagePreparer := &mediainspect.ImagePreparer{
		Canvas:  ports.Workspace.Canvas,
		Prepare: ports.Workspace.ImagePrepare,
	}
	promptBuilder := &prompting.Builder{
		PromptAssetDir: cfg.PromptAssetDir,
		SkillFS:        builtinSkillsFS,
	}
	svc := &Service{
		store: store, ports: ports, cfg: cfg, logger: logger, metrics: metrics,
		broker: broker, memory: memoryService, counter: counter,
		videoAnalyzer: videoAnalyzer, imagePreparer: imagePreparer, promptBuilder: promptBuilder,
		rootCtx: rootCtx, rootCancel: rootCancel,
		sessions:          make(map[string]*runSession),
		pendingReschedule: make(map[string]bool),
		replaySem:         make(chan struct{}, 4),
		replayingIntents:  make(map[string]struct{}),
	}
	// 独立注入零 DB 的 videoAnalyzer / imagePreparer，彻底斩断 Service <-> tools.Registry 循环依赖。
	svc.registry = tools.NewRegistry(ports.Workspace.Canvas, ports.Media.Catalog, ports.Execution.Skills, ports.Media.Media, memoryService, videoAnalyzer, imagePreparer).
		WithKnowledge(ports.Execution.Knowledge).
		WithMediaAssets(ports.Media.Assets).
		WithAnchorCards(ports.Execution.AnchorCards).
		WithLocalBridge(ports.Execution.LocalBridge)
	svc.waitingEng = waiting.NewEngine(waiting.EngineDeps{
		Store:  waitingStoreAdapter{Store: store},
		Logger: logger,
		Hooks: waiting.RunLifecycleHooks{
			OnPublishRun: broker.Publish,
			OnRunExpired: func(ctx context.Context, runID string, _ *agentmodel.WaitingCall) {
				if svc.mediaBatch != nil {
					if err := svc.mediaBatch.Runner().CloseAfterStop(ctx, runID); err != nil {
						logger.Warn("close media batch after waiting expiry failed", "run_id", runID, "err", err)
					}
				}
			},
			OnScanError: func() { svc.recordRecovery("scan_error") },
		},
		DefaultMediaTTL: 60 * time.Minute,
	})
	svc.mediaWaiters = waiting.NewMediaWaiterPool(
		func(ctx context.Context, card agentdto.ActionCard, taskID string) (bool, error) {
			return svc.observeRunningMediaCard(ctx, card, taskID)
		},
		waiting.MediaWaiterOptions{
			Logger: logger,
			OnPermanentFailure: func(ctx context.Context, card agentdto.ActionCard, taskID string, err error) {
				svc.waitingEng.FailObservedMediaCard(ctx, card, taskID, err, svc.finishApprovalWaiting)
			},
		},
	)
	svc.mediaBatch = mediabatch.New(mediabatch.Deps{
		Store:            store,
		Canvas:           ports.Workspace.Canvas,
		Media:            ports.Media.Media,
		ActiveTaskBudget: ports.Media.ActiveTaskBudget,
		Logger:           logger,
		LeaseOwner:       cfg.InstanceID,
		LeaseTTL:         cfg.LeaseTTL,
		Hooks: mediabatch.Hooks{
			SubmitItem:   svc.submitMediaBatchItem,
			ObserveItem:  svc.observeMediaBatchItem,
			EmitProgress: svc.emitMediaBatchProgress,
			WakeRun:      svc.wakeRunAfterMediaBatch,
		},
	})
	svc.paymentSvc = payment.New(payment.Deps{
		Store:    paymentStoreAdapter{Store: store},
		Canvas:   ports.Workspace.Canvas,
		Media:    ports.Media.Media,
		Usage:    ports.Media.Usage,
		Executor: servicePaymentExecutor{svc: svc},
		Logger:   logger,
		Hooks: payment.Hooks{
			RequireActiveAccount: svc.requireActiveAccount,
			LoadToolPolicy: func(ctx context.Context, runID, userID, scene string) (agentdto.ToolPolicy, error) {
				return svc.loadToolPolicy(ctx, runID, userID, scene)
			},
			FreezeStep: svc.freezeStep,
			ParseRunMediaCounts: func(stateJSON string) (int, int, error) {
				st, err := parseRunState(stateJSON)
				if err != nil {
					return 0, 0, err
				}
				return st.GeneratedMediaTasks, st.GeneratedVideoSecs, nil
			},
			OnWaitingStagePending: func(ctx context.Context, runID string, next *agentdto.ActionCard, now time.Time) {
				if next != nil {
					svc.updateWaitingStagePending(ctx, runID, next, now)
				}
			},
			OnMediaMutationNotUndoable: svc.recordMediaMutationNotUndoable,
			OnRefreshCheckpoint: func(ctx context.Context, userID, projectID, conversationID string) {
				_, _ = svc.conversationWork(ctx, userID, agentdto.WorkRequest{Project: projectID, Conversation: conversationID}, "read", nil)
			},
			ReviseBatch: svc.reviseMediaBatchAction,
		},
	})
	return svc
}

// Memory 返回长期记忆独立子服务，供 handler 直接注入（零薄转发）。
func (s *Service) Memory() *memory.Service { return s.memory }

// VideoAnalyzer 返回零 DB 视频分析独立子服务，供外部集成测试与工具直连。
func (s *Service) VideoAnalyzer() *mediainspect.VideoAnalyzer { return s.videoAnalyzer }

// NotifyTaskDone 接收来自 generation 终态提交后的零轮询推送，O(1) 即时唤醒单张观察池与批量并发调度器。
func (s *Service) NotifyTaskDone(taskID string) {
	if s == nil {
		return
	}
	if s.mediaWaiters != nil {
		s.mediaWaiters.NotifyTaskDone(taskID)
	}
	if s.mediaBatch != nil {
		s.mediaBatch.Runner().NotifyTaskDone(taskID)
	}
}

func (s *Service) Broker() *EventBroker { return s.broker }

func newRunSession() *runSession {
	return &runSession{
		readCache:  agentservice.NewReadCache(),
		tokenCache: agentservice.NewTokenCountCache(512),
	}
}

// spawnManaged 在生命周期锁保护下检查关停状态并登记 WaitGroup，
// 根除 Close() 的 wg.Wait() 与并发 wg.Add(1) 之间的竞态 panic，并统一通过 RecoverGoroutine 捕获协程 panic。
func (s *Service) spawnManaged(component string, fn func()) bool {
	s.lifecycleMu.Lock()
	if s.closing || s.closed.Load() {
		s.lifecycleMu.Unlock()
		return false
	}
	s.wg.Add(1)
	s.lifecycleMu.Unlock()
	go func() {
		defer s.wg.Done()
		defer observability.RecoverGoroutine(component, nil)
		fn()
	}()
	return true
}

func (s *Service) tryStartRunSession(runID string) bool {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if s.sessions == nil {
		s.sessions = make(map[string]*runSession)
	}
	if _, exists := s.sessions[runID]; exists {
		return false
	}
	s.sessions[runID] = newRunSession()
	return true
}

func (s *Service) isRunSessionActive(runID string) bool {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	_, exists := s.sessions[runID]
	return exists
}

// finishRunSession 释放当前 Run 会话槽位；若期间收到恢复重调度请求，则原子接续零延迟重新调度。
func (s *Service) finishRunSession(runID string) {
	s.sessionsMu.Lock()
	delete(s.sessions, runID)
	reschedule := s.pendingReschedule[runID]
	delete(s.pendingReschedule, runID)
	if reschedule && !s.closed.Load() {
		s.sessions[runID] = newRunSession()
	} else {
		reschedule = false
	}
	s.sessionsMu.Unlock()
	if reschedule {
		s.launchStartedRunSession(runID, "agent_coordinator")
	}
}

func (s *Service) readCacheForRun(runID string) *agentservice.ReadCache {
	s.sessionsMu.Lock()
	session := s.sessions[runID]
	s.sessionsMu.Unlock()
	if session != nil && session.readCache != nil {
		return session.readCache
	}
	// 非本实例执行中的 Run 不在 sessions 中常驻分配缓存，避免审批等异步路径造成内存泄漏。
	return agentservice.NewReadCache()
}

func (s *Service) invalidateReadCache(runID string) {
	s.sessionsMu.Lock()
	session := s.sessions[runID]
	s.sessionsMu.Unlock()
	if session != nil && session.readCache != nil {
		session.readCache.Invalidate()
	}
}

func (s *Service) tokenCounterForRun(runID, modelKey string) agentservice.TokenCounter {
	if s.counter == nil {
		s.counter = agentservice.HeuristicTokenCounter{}
	}
	s.sessionsMu.Lock()
	session := s.sessions[runID]
	s.sessionsMu.Unlock()
	if session != nil && session.tokenCache != nil {
		return session.tokenCache.Wrap(s.counter, modelKey)
	}
	return s.counter
}

func (s *Service) releaseRunCaches(runID string) {
	s.sessionsMu.Lock()
	if session := s.sessions[runID]; session != nil {
		session.readCache = agentservice.NewReadCache()
		session.tokenCache = agentservice.NewTokenCountCache(512)
	}
	s.sessionsMu.Unlock()
}

// Close 取消活跃运行上下文并优雅关闭共享 Bridge Server；服务关停只取消进程、不写 cancelled，重启后由恢复 worker 接管。
// 严格共用单一截止时间：先锁内阻断新协程并取消运行上下文 → 在预算内等待在途协程完成收尾回调 → 最后关闭共享 Bridge Server。
func (s *Service) Close(timeout time.Duration) {
	s.lifecycleMu.Lock()
	if s.closing {
		s.lifecycleMu.Unlock()
		return
	}
	s.closing = true
	s.closed.Store(true)
	s.lifecycleMu.Unlock()

	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	// 为活跃会话排空（60%）与共享 Bridge Server 关停（40%）拆分独立子预算，
	// 避免慢会话耗时吃光总预算导致 Bridge Server 拿到已过期 context 无法体面关闭；
	// 若会话提前排空，剩余时间一并留给 Bridge Server。
	deadline := time.Now().Add(timeout)
	waitBudget := timeout * 60 / 100
	if waitBudget <= 0 {
		waitBudget = timeout
	}
	bridgeMinBudget := timeout - waitBudget
	if bridgeMinBudget <= 0 {
		bridgeMinBudget = time.Second
	}

	if s.mediaWaiters != nil {
		s.mediaWaiters.Close()
	}
	if s.mediaBatch != nil {
		s.mediaBatch.Runner().Close()
	}
	s.rootCancel()
	if s.ports.Runtime.Processes != nil {
		s.ports.Runtime.Processes.Shutdown()
	}

	// 在关闭共享 Bridge 前先等待活跃运行与重放协程完成在途收尾（租约释放/状态落盘）。
	done := make(chan struct{})
	go func() {
		defer observability.RecoverGoroutine("agent_coordinator", nil)
		s.wg.Wait()
		close(done)
	}()
	timer := time.NewTimer(waitBudget)
	select {
	case <-done:
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	case <-timer.C:
		s.logger.Warn("agent service close timed out waiting for running sessions", "wait_budget", waitBudget.String())
	}

	if closer, ok := s.ports.Runtime.Bridge.(BridgeCloser); ok && closer != nil {
		bridgeBudget := max(bridgeMinBudget, time.Until(deadline))
		closeCtx, cancel := context.WithTimeout(context.Background(), bridgeBudget)
		if err := closer.Close(closeCtx); err != nil {
			s.logger.Warn("close agent bridge server failed", "err", err)
		}
		cancel()
	}
}

func (s *Service) CreateRun(ctx context.Context, userID string, req agentdto.CreateRunRequest) (*agentdto.CreateRunResponse, error) {
	if err := agentservice.NormalizeCreateRequest(&req); err != nil {
		return nil, kernel.BadRequest(err.Error())
	}
	if s.ports.Workspace.Canvas == nil || s.ports.Media.Catalog == nil {
		return nil, kernel.NewAppError(503, "Agent 运行能力尚未就绪")
	}
	selection := normalizeSelection(req)
	req.ModelSelection = selection
	hash := agentservice.RequestHash(req)

	if existing, found, err := s.store.FindRunByIdempotency(ctx, userID, req.IdempotencyKey); err != nil {
		return nil, err
	} else if found && existing != nil {
		if existing.RequestHash != hash {
			appErr := kernel.Conflict("同一幂等键对应了不同的 Run 请求")
			appErr.Reason = kernel.ReasonIdempotencyKeyConflict
			return nil, appErr
		}
		snapshot, snapErr := s.snapshotWithProjection(ctx, existing)
		if snapErr != nil {
			return nil, snapErr
		}
		return &agentdto.CreateRunResponse{Run: snapshot, Cursor: snapshot.LatestEventSeq}, nil
	}
	if err := s.requireActiveAccount(ctx, userID); err != nil {
		return nil, err
	}
	if s.ports.Runtime.RunnerHealth != nil {
		if err := s.ports.Runtime.RunnerHealth(); err != nil {
			return nil, err
		}
	}

	project, err := s.ports.Workspace.Canvas.GetProject(ctx, userID, req.ProjectID)
	if err != nil {
		return nil, kernel.NotFound("画布不存在或无权访问")
	}
	if req.ExpectedRevision > 0 && req.ExpectedRevision != project.Revision {
		appErr := kernel.Conflict("画布内容已更新，请先同步画布后重试")
		appErr.Reason = kernel.ReasonCanvasRevisionConflict
		return nil, appErr
	}

	resolvedModel, err := s.ports.Media.Catalog.ResolveTextModel(ctx, userID, selection, nil)
	if err != nil {
		return nil, kernel.BadRequest("文本模型不可用：" + err.Error())
	}
	if !resolvedModel.SupportsNativeTools {
		return nil, kernel.NewBusinessError(kernel.ReasonAgentNotSupported, "当前文本模型协议不支持原生工具调用，请选择支持工具调用的模型")
	}
	thinkingLevel := agentservice.ResolveThinkingLevel(req.TextThinkingLevel, resolvedModel.ThinkingDefault, resolvedModel.ThinkingLevels, resolvedModel.SupportsThinking)

	// 彻底禁止复用已进入删除或已删除墓碑的 conversation_id：快速拒绝，严禁触发清库。
	if deleted, err := s.store.IsConversationDeleted(ctx, userID, req.ProjectID, req.ConversationID); err != nil {
		return nil, err
	} else if deleted {
		return nil, conversationDeletedError()
	}
	runID := "run-" + uuid.NewString()
	runContextData, err := s.memory.BuildRunContext(ctx, userID, req.ProjectID, req.Prompt, runID)
	if err != nil {
		s.logger.Error("build agent memory context failed", "user_id", userID, "err", err)
		return nil, kernel.NewAppError(500, "读取 Agent 记忆失败")
	}
	restoredState, err := s.restoreConversationAgentState(ctx, userID, req.ProjectID, req.ConversationID, project)
	if err != nil {
		s.logger.Error("restore agent conversation state failed", "user_id", userID, "project_id", req.ProjectID, "conversation_id", req.ConversationID, "err", err)
		return nil, kernel.NewAppError(500, "读取会话状态失败")
	}
	var skillPool prompting.FrozenSkillPool
	if s.ports.Execution.Skills != nil {
		availableSkills, skillErr := s.ports.Execution.Skills.ListAvailableSkills(ctx, userID)
		if skillErr != nil {
			s.logger.Error("list available agent skills failed", "user_id", userID, "err", skillErr)
			return nil, kernel.NewAppError(500, "读取可用技能目录失败")
		}
		skillPool, skillErr = prompting.BuildFrozenSkillPool(availableSkills, req.Prompt, req.PinnedSkillIDs)
		if skillErr != nil {
			return nil, skillErr
		}
	} else if len(req.PinnedSkillIDs) > 0 || len(prompting.ExtractPromptSkillMentions(req.Prompt)) > 0 {
		return nil, kernel.BadRequest("技能服务未启用，无法固定或点名技能")
	}
	var knowledgeState prompting.FrozenKnowledgeState
	if s.ports.Execution.Knowledge != nil {
		hasSystem, sysErr := s.ports.Execution.Knowledge.HasActiveSystemKnowledge(ctx)
		if sysErr != nil {
			s.logger.Warn("check system knowledge availability failed", "user_id", userID, "err", sysErr)
		}
		userSources, srcErr := s.ports.Execution.Knowledge.ListUserKnowledgeSources(ctx, userID)
		if srcErr != nil {
			s.logger.Warn("list user knowledge sources failed", "user_id", userID, "err", srcErr)
		}
		knowledgeState = prompting.BuildFrozenKnowledgeState(hasSystem, userSources, req.Prompt, req.Knowledge)
	}
	var localBridgeAvailable bool
	if s.ports.Execution.LocalBridge != nil {
		hasDevices, bridgeErr := s.ports.Execution.LocalBridge.HasActiveDevices(ctx, userID)
		if bridgeErr != nil {
			s.logger.Warn("check local bridge active devices failed", "user_id", userID, "err", bridgeErr)
		} else {
			localBridgeAvailable = hasDevices
		}
	}
	candidateCardsEnabled := runContextData.CandidateCardsEnabled
	state := &runState{
		Prompt: req.Prompt, References: req.References,
		SelectedNodeIDs:       uniqueNonEmpty(req.SelectedNodeIDs),
		SkillPool:             skillPool.Entries,
		PinnedSkillIDs:        skillPool.PinnedIDs,
		MentionedSkillIDs:     skillPool.MentionedIDs,
		SkillHints:            skillPool.Hints,
		Knowledge:             knowledgeState,
		AgentState:            restoredState,
		EnableVideoAnalysis:   req.EnableVideoAnalysis,
		LocalBridgeAvailable:  localBridgeAvailable,
		MemoryMode:            runContextData.MemoryMode,
		CandidateCardsEnabled: &candidateCardsEnabled,
		ThinkingLevel:         thinkingLevel, UserThinkingLevel: thinkingLevel,
		Model: resolvedModel, RouteID: resolvedModel.RouteID,
	}
	now := time.Now().UTC()
	budgetExpiresAt := now.Add(s.cfg.RunTimeout)
	run := &agentdto.AgentRun{
		ID: runID, UserID: userID, ProjectID: req.ProjectID, ConversationID: req.ConversationID,
		Status: agentdto.RunStatusQueued, IdempotencyKey: req.IdempotencyKey, RequestHash: hash,
		ModelSelectionJSON: encodeModelSelection(selection), ThinkingLevel: thinkingLevel,
		AgentTurnID: "agent-turn-" + uuid.NewString(), MaxCredits: req.MaxCredits, MaxSteps: req.MaxSteps,
		MaxGenerationTasks: req.MaxGenerationTasks, MaxVideoSeconds: req.MaxVideoSeconds,
		BudgetVersion: 1, BudgetExpiresAt: &budgetExpiresAt,
		StateJSON: encodeRunState(state), Revision: 2, CreatedAt: now, UpdatedAt: now,
	}
	runContext := &agentmodel.AgentRunContext{
		RunID: runID, MemoryMode: runContextData.MemoryMode,
		MemoryJSON: runContextData.MemoryJSON, WorkRecallJSON: runContextData.WorkRecallJSON, ProfileJSON: runContextData.ProfileJSON,
		CreatedAt: now, UpdatedAt: now,
	}
	// 建 Run、持久化冻结上下文与首条 run_status 事件合并为同一事务，彻底避免无事件孤儿 Run。
	createErr := s.store.Transaction(ctx, func(tx *repository.Store) error {
		if guard, ok := s.ports.Workspace.Canvas.(agentdto.CanvasRunGuardPort); ok {
			if err := guard.LockRunStart(ctx, tx.DB(), userID, req.ProjectID); err != nil {
				return err
			}
		}
		if err := tx.EnsureConversationNotDeleted(ctx, userID, req.ProjectID, req.ConversationID); err != nil {
			return err
		}
		permission, permErr := tx.Permission(ctx, userID, req.ProjectID, req.ConversationID)
		if permErr != nil {
			return permErr
		}
		run.BudgetPermissionVersion = permission.Version
		if err := tx.CreateRun(ctx, run); err != nil {
			return err
		}
		if err := tx.CreateRunContext(ctx, runContext); err != nil {
			return err
		}
		initialEvent := &agentdto.AgentRunEvent{
			RunID:       run.ID,
			Sequence:    1,
			Kind:        agentdto.EventRunStatus,
			PayloadJSON: marshalEventPayload(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusQueued, Revision: run.Revision}),
			CreatedAt:   now,
		}
		return tx.AppendEvent(ctx, initialEvent)
	})
	if createErr != nil {
		if errors.Is(createErr, repository.ErrConversationDeleted) {
			return nil, conversationDeletedError()
		}
		if existing, found, replayErr := s.store.FindRunByIdempotency(ctx, userID, req.IdempotencyKey); replayErr == nil && found && existing != nil {
			if existing.RequestHash != hash {
				appErr := kernel.Conflict("同一幂等键对应了不同的 Run 请求")
				appErr.Reason = kernel.ReasonIdempotencyKeyConflict
				return nil, appErr
			}
			snapshot, snapErr := s.snapshotWithProjection(ctx, existing)
			if snapErr != nil {
				return nil, snapErr
			}
			return &agentdto.CreateRunResponse{Run: snapshot, Cursor: snapshot.LatestEventSeq}, nil
		}
		return nil, createErr
	}
	s.broker.Publish(run.ID)
	createdRun, found, loadErr := s.store.GetRun(ctx, run.ID)
	if loadErr != nil {
		return nil, loadErr
	}
	if !found || createdRun == nil {
		createdRun = run
	}
	snapshot, snapErr := s.snapshotWithProjection(ctx, createdRun)
	if snapErr != nil {
		return nil, snapErr
	}
	s.recordRunMetric("queued")
	s.scheduleRun(run.ID)
	return &agentdto.CreateRunResponse{Run: snapshot, Cursor: snapshot.LatestEventSeq}, nil
}

func normalizeSelection(req agentdto.CreateRunRequest) agentdto.ModelSelection {
	selection := req.ModelSelection
	selection.LogicalModelID = kernel.FirstNonEmpty(selection.LogicalModelID, req.LogicalModelID)
	selection.ChannelID = kernel.FirstNonEmpty(selection.ChannelID, req.TextChannelID, req.ModelSelection.TextChannelID)
	selection.ModelKey = kernel.FirstNonEmpty(selection.ModelKey, req.TextModel, req.ModelSelection.TextModel)
	selection.TextModel = kernel.FirstNonEmpty(selection.TextModel, req.TextModel)
	selection.TextChannelID = kernel.FirstNonEmpty(selection.TextChannelID, req.TextChannelID)
	return selection
}

func uniqueNonEmpty(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func (s *Service) GetRun(ctx context.Context, userID, runID string) (*agentdto.RunSnapshot, error) {
	run, found, err := s.store.GetRunForUser(ctx, userID, runID)
	if err != nil {
		return nil, err
	}
	if !found || run == nil {
		return nil, kernel.NotFound("Run 不存在")
	}
	snapshot, err := s.snapshotWithProjection(ctx, run)
	if err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func (s *Service) ListRuns(ctx context.Context, userID, projectID, conversationID string) ([]agentdto.RunSnapshot, error) {
	runs, err := s.store.ListRunsByConversation(ctx, userID, projectID, conversationID, 20)
	if err != nil {
		return nil, err
	}
	out := make([]agentdto.RunSnapshot, 0, len(runs))
	for i := range runs {
		run := &runs[i]
		snapshot, snapErr := s.snapshotWithProjection(ctx, run)
		if snapErr != nil {
			return nil, snapErr
		}
		out = append(out, snapshot)
	}
	return out, nil
}

func (s *Service) recordRunMetric(status string) {
	recordRunMetric(s.metrics, status)
}

func recordNodeStartMetric(metrics *observability.Metrics, result, reason string) {
	if metrics != nil && metrics.AgentNodeStarts != nil {
		metrics.AgentNodeStarts.WithLabelValues(result, reason).Inc()
	}
}

func (s *Service) recordRecovery(result string) {
	if s.metrics != nil && s.metrics.AgentRecoveryRuns != nil {
		s.metrics.AgentRecoveryRuns.WithLabelValues(result).Inc()
	}
}

func (s *Service) recordRecoveryConflict(reason string) {
	if s.metrics != nil && s.metrics.AgentRecoveryConflicts != nil {
		s.metrics.AgentRecoveryConflicts.WithLabelValues(reason).Inc()
	}
}
