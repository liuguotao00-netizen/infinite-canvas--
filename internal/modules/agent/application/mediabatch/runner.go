package mediabatch

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
)

const (
	defaultRunnerFastInterval = 15 * time.Second
	defaultRunnerSlowInterval = 30 * time.Second
	defaultRunnerSlowAfter    = 2
	defaultBatchLeaseTTL      = 45 * time.Second
)

// RunnerDeps 聚合托管批量媒体调度器所需依赖。
type RunnerDeps struct {
	Store            Store
	ActiveTaskBudget agentdto.ActiveTaskBudgetPort
	Hooks            Hooks
	Logger           *slog.Logger
	LeaseOwner       string
	LeaseTTL         time.Duration
	FastInterval     time.Duration
	SlowInterval     time.Duration
	SlowAfterTicks   int
}

type batchWorker struct {
	batchID string
	wakeCh  chan struct{}
}

// Runner 是托管的批量并发媒体调度器：
//   - 维护 active（按 batchID 去重）与 taskIndex（taskID -> batchID）两张索引；
//   - 通过 NotifyTaskDone(taskID) 实现 O(1) 零轮询即时推进，并以 15s -> 30s 低频兜底定时器防丢通知；
//   - 支持 concurrency 与账号 ActiveTaskLimit 双重流控；
//   - 支持 canary 第 1 条落定停 canary_done 唤醒 Pi，全批落定停 done 唤醒 Pi；
//   - CloseAfterStop 立即取消全部 pending 项，保留已 submitted 项静默回写画布直至 inFlight==0 落 done 且绝不唤醒已取消 Run。
type Runner struct {
	mu               sync.Mutex
	active           map[string]*batchWorker
	taskIndex        map[string]string
	closed           bool
	rootCtx          context.Context
	cancel           context.CancelFunc
	wg               sync.WaitGroup
	store            Store
	activeTaskBudget agentdto.ActiveTaskBudgetPort
	hooks            Hooks
	logger           *slog.Logger
	leaseOwner       string
	leaseTTL         time.Duration
	fastInterval     time.Duration
	slowInterval     time.Duration
	slowAfterTicks   int
}

// NewRunner 构造托管批量媒体调度器。
func NewRunner(deps RunnerDeps) *Runner {
	fast := deps.FastInterval
	if fast <= 0 {
		fast = defaultRunnerFastInterval
	}
	slow := deps.SlowInterval
	if slow <= 0 {
		slow = defaultRunnerSlowInterval
	}
	if slow < fast {
		slow = fast
	}
	slowAfter := deps.SlowAfterTicks
	if slowAfter <= 0 {
		slowAfter = defaultRunnerSlowAfter
	}
	leaseTTL := deps.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = defaultBatchLeaseTTL
	}
	leaseOwner := strings.TrimSpace(deps.LeaseOwner)
	if leaseOwner == "" {
		leaseOwner = "mediabatch-" + uuid.NewString()
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{
		active:           make(map[string]*batchWorker),
		taskIndex:        make(map[string]string),
		rootCtx:          ctx,
		cancel:           cancel,
		store:            deps.Store,
		activeTaskBudget: deps.ActiveTaskBudget,
		hooks:            deps.Hooks,
		logger:           logger,
		leaseOwner:       leaseOwner,
		leaseTTL:         leaseTTL,
		fastInterval:     fast,
		slowInterval:     slow,
		slowAfterTicks:   slowAfter,
	}
}

// Start 启动或唤醒指定批次的托管并发调度协程（按 batchID 幂等去重）。
// 若批次尚在 approval 阶段，先 CAS 推进为 canary（Canary=true）或 running 并推送全量进度事件。
func (r *Runner) Start(batchID string) bool {
	batchID = strings.TrimSpace(batchID)
	if batchID == "" || r.store == nil {
		return false
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return false
	}
	if existing, ok := r.active[batchID]; ok {
		signalWake(existing.wakeCh)
		r.mu.Unlock()
		return true
	}
	worker := &batchWorker{
		batchID: batchID,
		wakeCh:  make(chan struct{}, 1),
	}
	r.active[batchID] = worker
	r.wg.Add(1)
	r.mu.Unlock()

	go r.runWorker(worker)
	return true
}

// NotifyTaskDone 以 O(1) 复杂度定位批次并即时非阻塞唤醒调度协程，实现零轮询推进。
func (r *Runner) NotifyTaskDone(taskID string) bool {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return false
	}
	r.mu.Lock()
	batchID, ok := r.taskIndex[taskID]
	if !ok {
		r.mu.Unlock()
		return false
	}
	worker := r.active[batchID]
	r.mu.Unlock()
	if worker == nil {
		return false
	}
	signalWake(worker.wakeCh)
	return true
}

// CloseAfterStop 在用户取消 Run 时调用：
// 立即 CAS 把所有 pending 条目置为 cancelled 并推送 media_batch_progress；
// 保留所有已 submitted 条目继续静默观察与画布回写，直至 inFlight==0 落 done 且绝不唤醒已取消 Run。
func (r *Runner) CloseAfterStop(ctx context.Context, runID string) error {
	if r.store == nil || strings.TrimSpace(runID) == "" {
		return nil
	}
	batch, found, err := r.store.LatestMediaBatchByRun(ctx, runID)
	if err != nil || !found || batch == nil {
		return err
	}
	if batch.Phase == agentdto.MediaBatchPhaseDone {
		return nil
	}
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			batch, found, err = r.store.GetMediaBatch(ctx, batch.ID)
			if err != nil || !found || batch == nil || batch.Phase == agentdto.MediaBatchPhaseDone {
				return err
			}
		}
		items, decErr := DecodeItems(batch.ItemsJSON)
		if decErr != nil {
			return decErr
		}
		now := time.Now().UTC()
		inFlight := 0
		changed := make([]BatchItem, 0)
		for i := range items {
			switch items[i].Status {
			case agentdto.MediaBatchItemPending:
				items[i].Status = agentdto.MediaBatchItemCancelled
				items[i].UpdatedAt = now
				changed = append(changed, items[i])
			case agentdto.MediaBatchItemSubmitting, agentdto.MediaBatchItemSubmitted:
				inFlight++
			}
		}
		nextPhase := batch.Phase
		if inFlight == 0 {
			nextPhase = agentdto.MediaBatchPhaseDone
		} else if nextPhase == agentdto.MediaBatchPhaseApproval || nextPhase == agentdto.MediaBatchPhaseCanaryDone {
			nextPhase = agentdto.MediaBatchPhaseRunning
		}
		encoded, encErr := EncodeItems(items)
		if encErr != nil {
			return encErr
		}
		ok, casErr := r.store.UpdateMediaBatchCAS(ctx, batch.ID, batch.Revision, map[string]any{
			"phase":      nextPhase,
			"items_json": encoded,
			"updated_at": now,
		})
		if casErr != nil {
			return casErr
		}
		if !ok {
			continue
		}
		batch.Phase = nextPhase
		batch.ItemsJSON = encoded
		batch.Revision++
		if nextPhase == agentdto.MediaBatchPhaseDone && r.hooks.FinishBatchApproval != nil {
			r.hooks.FinishBatchApproval(ctx, batch, items)
		}
		if r.hooks.EmitProgress != nil {
			if nextPhase == agentdto.MediaBatchPhaseDone {
				r.hooks.EmitProgress(ctx, batch.RunID, BuildProgressPayload(batch, items))
			} else if len(changed) > 0 {
				r.hooks.EmitProgress(ctx, batch.RunID, BuildDeltaProgressPayload(batch, len(items), changed...))
			}
		}
		if inFlight > 0 {
			r.indexSubmittedItems(batch.ID, items)
			r.Start(batch.ID)
		}
		return nil
	}
	return nil
}

// RecoverActiveBatches 在进程重启或恢复扫描时续接所有 canary / running 阶段的活跃批次。
func (r *Runner) RecoverActiveBatches(ctx context.Context) int {
	if r.store == nil {
		return 0
	}
	rows, err := r.store.ListActiveMediaBatches(ctx, 100)
	if err != nil {
		r.logger.Warn("recover active media batches failed", "err", err)
		return 0
	}
	started := 0
	for i := range rows {
		if items, decErr := DecodeItems(rows[i].ItemsJSON); decErr == nil {
			r.indexSubmittedItems(rows[i].ID, items)
		}
		if r.Start(rows[i].ID) {
			started++
		}
	}
	return started
}

// ActiveCount 返回当前仍在调度的活跃批次数量。
func (r *Runner) ActiveCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.active)
}

// Close 停止接受新批次并等待所有活跃调度协程体面退出。
func (r *Runner) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		r.wg.Wait()
		return
	}
	r.closed = true
	r.cancel()
	r.mu.Unlock()
	r.wg.Wait()
}

func (r *Runner) runWorker(w *batchWorker) {
	defer r.wg.Done()
	defer r.cleanupWorker(w)

	ticks := 0
	// 启动后立即推进首步，避免等待首个兜底定时器。
	if r.stepBatch(r.rootCtx, w.batchID) {
		return
	}
	timer := time.NewTimer(r.fastInterval)
	defer timer.Stop()

	for {
		select {
		case <-r.rootCtx.Done():
			return
		case <-w.wakeCh:
			if r.stepBatch(r.rootCtx, w.batchID) {
				return
			}
			resetRunnerTimer(timer, r.nextInterval(ticks))
		case <-timer.C:
			ticks++
			if r.stepBatch(r.rootCtx, w.batchID) {
				return
			}
			resetRunnerTimer(timer, r.nextInterval(ticks))
		}
	}
}

// stepBatch 执行一次批次状态推进：返回 true 表示该批次已进入暂停态（canary_done）或终态（done），协程应退出。
// 多实例保护：每次推进先抢占/续租批次调度租约，单条先 CAS 落盘 submitting + ClientTaskID 再调用外部 SubmitItem，
// 物理根绝跨实例重复提交与崩溃孤儿任务。
func (r *Runner) stepBatch(ctx context.Context, batchID string) bool {
	// 0. 抢占/续租批次调度租约（多实例集群单赢家调度）。
	claimed, leaseErr := r.store.ClaimMediaBatchLease(ctx, batchID, r.leaseOwner, r.leaseTTL, time.Now().UTC())
	if leaseErr != nil {
		r.logger.Warn("claim media batch lease failed", "batch_id", batchID, "err", leaseErr)
		return false
	}
	if !claimed {
		// 其他实例持有未过期租约，本实例退让等待兜底定时器再查。
		return false
	}

	batch, found, err := r.store.GetMediaBatch(ctx, batchID)
	if err != nil || !found || batch == nil {
		return err == nil
	}
	items, err := DecodeItems(batch.ItemsJSON)
	if err != nil {
		r.logger.Warn("decode media batch items failed", "batch_id", batchID, "err", err)
		return true
	}

	// 1. 若仍在 approval，先推进至 canary 或 running。
	if batch.Phase == agentdto.MediaBatchPhaseApproval {
		nextPhase := agentdto.MediaBatchPhaseRunning
		if batch.Canary {
			nextPhase = agentdto.MediaBatchPhaseCanary
		}
		now := time.Now().UTC()
		ok, casErr := r.store.UpdateMediaBatchCAS(ctx, batch.ID, batch.Revision, map[string]any{
			"phase":      nextPhase,
			"updated_at": now,
		})
		if casErr != nil {
			r.logger.Warn("promote media batch phase failed", "batch_id", batchID, "err", casErr)
			return false
		}
		if !ok {
			return false
		}
		batch.Phase = nextPhase
		batch.Revision++
		if r.hooks.EmitProgress != nil {
			r.hooks.EmitProgress(ctx, batch.RunID, BuildProgressPayload(batch, items))
		}
	}
	if batch.Phase == agentdto.MediaBatchPhaseDone || batch.Phase == agentdto.MediaBatchPhaseCanaryDone {
		return true
	}

	r.indexSubmittedItems(batch.ID, items)

	// 2. 优先对账残留的 submitting 过渡态条目（来自前任进程崩溃重启恢复）：
	// 按已落盘的 ClientTaskID 幂等查单，确认已建单则转 submitted/终态，确认未建单则收敛 failed，绝不重复提交。
	if reconciled := r.reconcileSubmittingItems(ctx, batch, items); len(reconciled) > 0 {
		if !r.persistItemsCAS(ctx, batch, items, false, reconciled) {
			return false
		}
	}

	// 3. 观察所有已 submitted 条目。
	changed := make([]BatchItem, 0)
	if r.hooks.ObserveItem != nil {
		now := time.Now().UTC()
		for i := range items {
			if items[i].Status != agentdto.MediaBatchItemSubmitted {
				continue
			}
			status, errMsg, done, obsErr := r.hooks.ObserveItem(ctx, batch, &items[i])
			if obsErr != nil {
				r.logger.Warn("observe media batch item failed", "batch_id", batchID, "node_id", items[i].NodeID, "err", obsErr)
				continue
			}
			if !done {
				continue
			}
			r.unindexTask(items[i].TaskID)
			switch status {
			case agentdto.MediaBatchItemSucceeded, agentdto.MediaBatchItemFailed, agentdto.MediaBatchItemCancelled:
				items[i].Status = status
			default:
				items[i].Status = agentdto.MediaBatchItemFailed
			}
			items[i].Error = errMsg
			items[i].UpdatedAt = now
			changed = append(changed, items[i])
		}
	}
	if len(changed) > 0 {
		if !r.persistItemsCAS(ctx, batch, items, false, changed) {
			return false
		}
	}

	// 4. 检查 canary 第 1 条是否已落定，或全批是否已落定。
	if r.maybeFinishOrPause(ctx, batch, items) {
		return true
	}

	// 5. 计算可用并发槽并逐条执行「先占 submitting(CAS) → 外部 SubmitItem → 重读按索引 CAS 回写」两阶段提交。
	if r.hooks.SubmitItem == nil {
		return false
	}
	inFlight, pendingCount := countBatchStatus(items)
	if pendingCount == 0 {
		return false
	}
	slots := r.availableSlots(ctx, batch, inFlight)
	if slots <= 0 {
		return false
	}
	submittedAny := false
	for i := range items {
		if slots <= 0 || (batch.Phase == agentdto.MediaBatchPhaseCanary && i > 0) {
			break
		}
		if items[i].Status != agentdto.MediaBatchItemPending {
			continue
		}
		renewed, renewErr := r.store.RenewMediaBatchLease(ctx, batch.ID, r.leaseOwner, r.leaseTTL, time.Now().UTC())
		if renewErr != nil || !renewed {
			// 失租时立即中止后续提交，防止双实例竞态。
			return false
		}
		// 阶段 A：先在内存生成稳定 ClientTaskID 并 CAS 落盘 pending → submitting。
		// 若 CAS 失败（例如并发触发了 CloseAfterStop 取消 pending 项），立即中止，0 外部调用！
		now := time.Now().UTC()
		nextAttempt := items[i].Attempts + 1
		clientTaskID := fmt.Sprintf("batch:%s:%d:%d", batch.ID, items[i].Index, nextAttempt)
		items[i].Status = agentdto.MediaBatchItemSubmitting
		items[i].ClientTaskID = clientTaskID
		items[i].Attempts = nextAttempt
		items[i].Error = ""
		items[i].UpdatedAt = now
		if !r.persistItemsCAS(ctx, batch, items, false, nil) {
			return false
		}

		// 阶段 B：落盘占位成功后，在事务外调用 SubmitItem。
		submitCopy := items[i]
		taskID, subErr := r.hooks.SubmitItem(ctx, batch, &submitCopy)

		// 阶段 C：重读最新 batch 按索引回写 submitting → submitted/failed，
		// 绝不覆盖提交期间并发 CloseAfterStop 写入的其他条目的 cancelled 状态。
		updatedBatch, updatedItems, committed := r.commitSubmittingOutcome(ctx, batch.ID, i, clientTaskID, taskID, subErr)
		if !committed {
			return false
		}
		batch = updatedBatch
		items = updatedItems
		submittedAny = true
		slots--
		if batch.Phase == agentdto.MediaBatchPhaseDone || batch.Phase == agentdto.MediaBatchPhaseCanaryDone {
			return true
		}
	}
	if submittedAny {
		return r.maybeFinishOrPause(ctx, batch, items)
	}
	return false
}

// reconcileSubmittingItems 对进程崩溃遗留的 submitting 条目逐条执行幂等查单对账。
func (r *Runner) reconcileSubmittingItems(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem) []BatchItem {
	changed := make([]BatchItem, 0)
	now := time.Now().UTC()
	for i := range items {
		if items[i].Status != agentdto.MediaBatchItemSubmitting {
			continue
		}
		if r.hooks.ReconcileSubmittingItem == nil {
			items[i].Status = agentdto.MediaBatchItemFailed
			items[i].Error = "提交中断且未配置对账回调，请重试"
			items[i].UpdatedAt = now
			changed = append(changed, items[i])
			continue
		}
		taskID, status, errMsg, done, foundTask, recErr := r.hooks.ReconcileSubmittingItem(ctx, batch, &items[i])
		if recErr != nil {
			r.logger.Warn("reconcile submitting batch item failed", "batch_id", batch.ID, "node_id", items[i].NodeID, "err", recErr)
			continue
		}
		if !foundTask {
			items[i].Status = agentdto.MediaBatchItemFailed
			if strings.TrimSpace(errMsg) == "" {
				errMsg = "提交中断，上游未创建任务，可重试"
			}
			items[i].Error = errMsg
			items[i].UpdatedAt = now
			changed = append(changed, items[i])
			continue
		}
		items[i].TaskID = strings.TrimSpace(taskID)
		if done {
			switch status {
			case agentdto.MediaBatchItemSucceeded, agentdto.MediaBatchItemFailed, agentdto.MediaBatchItemCancelled:
				items[i].Status = status
			default:
				items[i].Status = agentdto.MediaBatchItemFailed
			}
			items[i].Error = errMsg
		} else {
			items[i].Status = agentdto.MediaBatchItemSubmitted
			items[i].Error = ""
			r.indexTask(items[i].TaskID, batch.ID)
		}
		items[i].UpdatedAt = now
		changed = append(changed, items[i])
	}
	return changed
}

// commitSubmittingOutcome 在 SubmitItem 返回后重读最新 batch，仅将匹配 clientTaskID 的 submitting 条目
// 原子回写为 submitted 或 failed（CAS 冲突有限重试，避免覆盖并发 CloseAfterStop 取消的其他 pending 条目）。
func (r *Runner) commitSubmittingOutcome(ctx context.Context, batchID string, itemIdx int, clientTaskID, taskID string, subErr error) (*agentmodel.MediaBatch, []BatchItem, bool) {
	for attempt := 0; attempt < 5; attempt++ {
		latest, found, err := r.store.GetMediaBatch(ctx, batchID)
		if err != nil || !found || latest == nil {
			return nil, nil, false
		}
		items, decErr := DecodeItems(latest.ItemsJSON)
		if decErr != nil || itemIdx < 0 || itemIdx >= len(items) {
			return nil, nil, false
		}
		if items[itemIdx].Status != agentdto.MediaBatchItemSubmitting || items[itemIdx].ClientTaskID != clientTaskID {
			return latest, items, true
		}
		now := time.Now().UTC()
		if subErr != nil {
			items[itemIdx].Status = agentdto.MediaBatchItemFailed
			items[itemIdx].Error = subErr.Error()
		} else {
			items[itemIdx].Status = agentdto.MediaBatchItemSubmitted
			items[itemIdx].TaskID = strings.TrimSpace(taskID)
			items[itemIdx].Error = ""
			r.indexTask(items[itemIdx].TaskID, latest.ID)
		}
		items[itemIdx].UpdatedAt = now
		if r.persistItemsCAS(ctx, latest, items, false, []BatchItem{items[itemIdx]}) {
			// 单调跃迁 submitting→submitted 后触发一次非阻塞首检，
			// 彻底消灭 SubmitItem 返回与 indexTask 之间因极速完成错过 NotifyTaskDone 导致的 15s 盲区。
			if subErr == nil && items[itemIdx].TaskID != "" {
				r.NotifyTaskDone(items[itemIdx].TaskID)
			}
			return latest, items, true
		}
	}
	return nil, nil, false
}

func (r *Runner) maybeFinishOrPause(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem) bool {
	inFlight, pendingCount := countBatchStatus(items)
	if batch.Phase == agentdto.MediaBatchPhaseCanary && len(items) > 0 && isItemTerminal(items[0].Status) {
		targetPhase := agentdto.MediaBatchPhaseCanaryDone
		if pendingCount == 0 && inFlight == 0 {
			targetPhase = agentdto.MediaBatchPhaseDone
		}
		return r.transitionPhaseAndWake(ctx, batch, items, targetPhase)
	}
	if inFlight == 0 && pendingCount == 0 {
		return r.transitionPhaseAndWake(ctx, batch, items, agentdto.MediaBatchPhaseDone)
	}
	return false
}

func (r *Runner) availableSlots(ctx context.Context, batch *agentmodel.MediaBatch, inFlight int) int {
	maxConc := batch.Concurrency
	if maxConc <= 0 {
		maxConc = DefaultConcurrency
	}
	if batch.Phase == agentdto.MediaBatchPhaseCanary {
		maxConc = 1
	}
	slots := maxConc - inFlight
	if slots <= 0 {
		return 0
	}
	if r.activeTaskBudget != nil {
		limit, limErr := r.activeTaskBudget.ActiveTaskLimit(ctx)
		if limErr == nil && limit > 0 {
			active, cntErr := r.activeTaskBudget.ActiveTaskCount(ctx, batch.UserID)
			if cntErr == nil {
				remaining := limit - int(active)
				if remaining < slots {
					slots = remaining
				}
			}
		}
	}
	if slots < 0 {
		return 0
	}
	return slots
}

func (r *Runner) persistItemsCAS(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem, full bool, changed []BatchItem) bool {
	encoded, err := EncodeItems(items)
	if err != nil {
		return false
	}
	now := time.Now().UTC()
	ok, err := r.store.UpdateMediaBatchCAS(ctx, batch.ID, batch.Revision, map[string]any{
		"items_json": encoded,
		"updated_at": now,
	})
	if err != nil || !ok {
		return false
	}
	batch.ItemsJSON = encoded
	batch.Revision++
	batch.UpdatedAt = now
	if r.hooks.EmitProgress != nil {
		if full {
			r.hooks.EmitProgress(ctx, batch.RunID, BuildProgressPayload(batch, items))
		} else if len(changed) > 0 {
			r.hooks.EmitProgress(ctx, batch.RunID, BuildDeltaProgressPayload(batch, len(items), changed...))
		}
	}
	return true
}

func (r *Runner) transitionPhaseAndWake(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem, targetPhase string) bool {
	now := time.Now().UTC()
	ok, err := r.store.UpdateMediaBatchCAS(ctx, batch.ID, batch.Revision, map[string]any{
		"phase":      targetPhase,
		"updated_at": now,
	})
	if err != nil || !ok {
		return false
	}
	batch.Phase = targetPhase
	batch.Revision++
	batch.UpdatedAt = now
	if targetPhase == agentdto.MediaBatchPhaseDone && r.hooks.FinishBatchApproval != nil {
		r.hooks.FinishBatchApproval(ctx, batch, items)
	}
	if r.hooks.EmitProgress != nil {
		r.hooks.EmitProgress(ctx, batch.RunID, BuildProgressPayload(batch, items))
	}
	// 严格守卫：已取消/终态 Run 绝不唤醒！
	if r.hooks.WakeRun != nil && r.isRunWakeable(ctx, batch.RunID) {
		r.hooks.WakeRun(ctx, batch, targetPhase)
	}
	return true
}

func (r *Runner) isRunWakeable(ctx context.Context, runID string) bool {
	if strings.TrimSpace(runID) == "" {
		return false
	}
	run, found, err := r.store.GetRun(ctx, runID)
	if err != nil || !found || run == nil {
		return false
	}
	return !agentservice.IsTerminalStatus(run.Status)
}

func (r *Runner) indexSubmittedItems(batchID string, items []BatchItem) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, it := range items {
		if it.Status == agentdto.MediaBatchItemSubmitted && strings.TrimSpace(it.TaskID) != "" {
			r.taskIndex[strings.TrimSpace(it.TaskID)] = batchID
		}
	}
}

func (r *Runner) indexTask(taskID, batchID string) {
	if taskID = strings.TrimSpace(taskID); taskID != "" {
		r.mu.Lock()
		r.taskIndex[taskID] = batchID
		r.mu.Unlock()
	}
}

func (r *Runner) unindexTask(taskID string) {
	if taskID = strings.TrimSpace(taskID); taskID != "" {
		r.mu.Lock()
		delete(r.taskIndex, taskID)
		r.mu.Unlock()
	}
}

func (r *Runner) cleanupWorker(w *batchWorker) {
	r.mu.Lock()
	if cur, ok := r.active[w.batchID]; ok && cur == w {
		delete(r.active, w.batchID)
	}
	for taskID, bid := range r.taskIndex {
		if bid == w.batchID {
			delete(r.taskIndex, taskID)
		}
	}
	r.mu.Unlock()
}

func (r *Runner) nextInterval(ticks int) time.Duration {
	if ticks >= r.slowAfterTicks {
		return r.slowInterval
	}
	return r.fastInterval
}
