package application

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

var (
	resourceKeyPattern = regexp.MustCompile(`resource:([A-Za-z0-9_-]{1,80})`)
	resourceURLPattern = regexp.MustCompile(`/api/resources/([A-Za-z0-9_-]{1,80})(?:/file)?`)
)

// taskContentCleanupState 持久化正文清理后的资源回收候选，避免清正文后丢失引用。
type taskContentCleanupState struct {
	ResourceIDs        []string `json:"resourceIds"`
	Pending            []string `json:"pending"`
	OriginalDiagnostic string   `json:"originalDiagnostic,omitempty"`
}

type taskContentCleanupEnvelope struct {
	TaskContentCleanup *taskContentCleanupState `json:"taskContentCleanup,omitempty"`
}

// RunTaskContentCleanup 清理到期草稿正文与可回收的隐藏任务正文，保留防重最小回执。
func (svc Service) RunTaskContentCleanup(ctx context.Context) error {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	svc.cleanupTaskContentsOnce(ctx, time.Now())
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			svc.cleanupTaskContentsOnce(ctx, time.Now())
		}
	}
}

func (svc Service) cleanupTaskContentsOnce(ctx context.Context, now time.Time) {
	if ctx.Err() != nil || svc.store == nil {
		return
	}
	// 多实例部署下通过 PG 独占连接咨询锁保证每周期仅一个实例执行全表草稿/隐藏任务正文清理。
	if _, err := database.TryWithAdvisoryLock(ctx, svc.store, "task-content-cleanup", func(lockCtx context.Context) error {
		svc.cleanupTaskContentsLocked(lockCtx, now)
		return nil
	}); err != nil && ctx.Err() == nil {
		slog.Warn("task content cleanup advisory lock failed", "err", err)
	}
}

func (svc Service) cleanupTaskContentsLocked(ctx context.Context, now time.Time) {
	if ctx.Err() != nil {
		return
	}
	store := generationrepository.NewStore(svc.store)
	pending := 0
	listed := false
	if rows, err := store.ListExpiredDraftContents(now, 50); err != nil {
		slog.Warn("list expired drafts failed", "err", err)
	} else {
		listed = true
		pending += len(rows)
		for i := range rows {
			if ctx.Err() != nil {
				return
			}
			if err := svc.purgeTaskContentAndRelease(ctx, rows[i], now); err != nil {
				svc.metrics.IncTaskCleanupResult("draft", "failed")
				slog.Warn("purge draft content failed", "task", rows[i].ID, "err", err)
			} else {
				svc.metrics.IncTaskCleanupResult("draft", "deleted")
			}
		}
	}
	if rows, err := store.ListPurgeableHiddenTasks(50); err != nil {
		slog.Warn("list purgeable hidden tasks failed", "err", err)
	} else {
		listed = true
		pending += len(rows)
		for i := range rows {
			if ctx.Err() != nil {
				return
			}
			if !svc.hiddenTaskReadyToPurge(rows[i]) {
				svc.metrics.IncTaskCleanupResult("hidden_task", "skipped")
				continue
			}
			if err := svc.purgeTaskContentAndRelease(ctx, rows[i], now); err != nil {
				svc.metrics.IncTaskCleanupResult("hidden_task", "failed")
				slog.Warn("purge hidden task content failed", "task", rows[i].ID, "err", err)
			} else {
				svc.metrics.IncTaskCleanupResult("hidden_task", "deleted")
			}
		}
	}
	if rows, err := store.ListPendingTaskResourceCleanup(50); err != nil {
		slog.Warn("list pending task resource cleanup failed", "err", err)
	} else {
		listed = true
		pending += len(rows)
		for i := range rows {
			if ctx.Err() != nil {
				return
			}
			if err := svc.releasePendingTaskResources(ctx, rows[i]); err != nil {
				slog.Warn("release purged task resources failed", "task", rows[i].ID, "err", err)
			}
		}
	}
	if listed {
		svc.metrics.SetWorkerPendingItems("task_content_cleanup", pending)
	}
	if rows, err := store.ListStaleAgentDrafts(now, 20); err != nil {
		slog.Warn("list stale agent drafts failed", "err", err)
	} else {
		for i := range rows {
			if ctx.Err() != nil {
				return
			}
			svc.failStaleAgentDraft(rows[i], now)
		}
	}
}

// purgeTaskContentAndRelease 先持久化资源候选，再清正文，最后按引用回收媒体。
func (svc Service) purgeTaskContentAndRelease(ctx context.Context, task generationdto.Task, now time.Time) error {
	store := generationrepository.NewStore(svc.store)
	latest, err := store.GetTask(task.ID)
	if err != nil {
		return err
	}
	if latest == nil {
		return nil
	}
	if latest.ContentPurgedAt != nil {
		return svc.releasePendingTaskResources(ctx, *latest)
	}
	resourceIDs, err := collectTaskResourceIDs(*latest)
	if err != nil {
		return err
	}
	state := taskContentCleanupState{
		ResourceIDs:        resourceIDs,
		Pending:            append([]string{}, resourceIDs...),
		OriginalDiagnostic: originalDiagnosticJSON(latest.ExecutionDiagnosticJSON),
	}
	payload, err := json.Marshal(taskContentCleanupEnvelope{TaskContentCleanup: &state})
	if err != nil {
		return err
	}
	if err := store.SaveTaskCleanupDiagnostic(latest.ID, string(payload)); err != nil {
		return err
	}
	if err := store.PurgeTaskContent(latest.ID, now); err != nil {
		return err
	}
	purged, err := store.GetTask(latest.ID)
	if err != nil {
		return err
	}
	if purged == nil {
		return nil
	}
	return svc.releasePendingTaskResources(ctx, *purged)
}

func (svc Service) releasePendingTaskResources(ctx context.Context, task generationdto.Task) error {
	state, ok := parseTaskContentCleanupState(task.ExecutionDiagnosticJSON)
	if !ok {
		return nil
	}
	if svc.deps.Storage.ReleaseUnreferencedResource == nil {
		for range state.Pending {
			svc.metrics.IncTaskCleanupResult("resource", "skipped")
		}
		return nil
	}
	store := generationrepository.NewStore(svc.store)
	remaining := make([]string, 0, len(state.Pending))
	var firstErr error
	for _, resourceID := range state.Pending {
		if ctx.Err() != nil {
			remaining = append(remaining, resourceID)
			if firstErr == nil {
				firstErr = ctx.Err()
			}
			svc.metrics.IncTaskCleanupResult("resource", "failed")
			continue
		}
		retained, err := svc.resourceStillHeldByHistory(resourceID)
		if err != nil {
			remaining = append(remaining, resourceID)
			if firstErr == nil {
				firstErr = err
			}
			svc.metrics.IncTaskCleanupResult("resource", "failed")
			continue
		}
		if retained {
			svc.metrics.IncTaskCleanupResult("resource", "retained")
			continue
		}
		stillReferenced, releaseErr := svc.deps.Storage.ReleaseUnreferencedResource(ctx, task.UserID, resourceID)
		if releaseErr != nil {
			remaining = append(remaining, resourceID)
			if firstErr == nil {
				firstErr = releaseErr
			}
			svc.metrics.IncTaskCleanupResult("resource", "failed")
			continue
		}
		if stillReferenced {
			svc.metrics.IncTaskCleanupResult("resource", "retained")
			continue
		}
		svc.metrics.IncTaskCleanupResult("resource", "deleted")
	}
	state.Pending = remaining
	if len(remaining) > 0 {
		payload, err := json.Marshal(taskContentCleanupEnvelope{TaskContentCleanup: &state})
		if err != nil {
			return err
		}
		if saveErr := store.SaveTaskCleanupDiagnostic(task.ID, string(payload)); saveErr != nil {
			return saveErr
		}
		return firstErr
	}
	return store.SaveTaskCleanupDiagnostic(task.ID, state.OriginalDiagnostic)
}

func (svc Service) resourceStillHeldByHistory(resourceID string) (bool, error) {
	return generationrepository.NewStore(svc.store).VisibleHistoryReferencesResource(resourceID)
}

func collectTaskResourceIDs(task generationdto.Task) ([]string, error) {
	seen := map[string]struct{}{}
	var ids []string
	add := func(id string) {
		id = storagesvc.ValidResourceID(id)
		if id == "" {
			return
		}
		if _, exists := seen[id]; exists {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	scanText := func(value string) {
		for _, match := range resourceKeyPattern.FindAllStringSubmatch(value, -1) {
			add(match[1])
		}
		for _, match := range resourceURLPattern.FindAllStringSubmatch(value, -1) {
			add(match[1])
		}
		collectJSONResourceIDs(value, add)
	}
	for _, value := range []string{task.Prompt, task.InputJSON, task.ResultJSON, task.TextDraft, task.WorkflowPlanJSON, task.ProtocolBindingJSON} {
		scanText(value)
	}
	if strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		checkpoint, err := generationsvc.DecodeMediaCheckpoint(&task)
		if err != nil {
			return nil, err
		}
		for _, item := range checkpoint.Items {
			add(item.ResourceID)
			scanText(item.Reference.URL)
		}
	}
	return ids, nil
}

func collectJSONResourceIDs(raw string, add func(string)) {
	raw = strings.TrimSpace(raw)
	if raw == "" || (raw[0] != '{' && raw[0] != '[') {
		return
	}
	var payload any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return
	}
	walkJSONResourceIDs(payload, add)
}

func walkJSONResourceIDs(value any, add func(string)) {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if text, ok := child.(string); ok {
				switch key {
				case "resourceId", "storageKey", "url", "dataUrl", "coverUrl", "imageUrl", "videoUrl", "audioUrl":
					if id := storagesvc.ParseResourceID(text); id != "" {
						add(id)
					} else if key == "resourceId" {
						add(text)
					}
				}
			}
			walkJSONResourceIDs(child, add)
		}
	case []any:
		for _, child := range item {
			walkJSONResourceIDs(child, add)
		}
	}
}

func parseTaskContentCleanupState(raw string) (taskContentCleanupState, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.Contains(raw, `"taskContentCleanup"`) {
		return taskContentCleanupState{}, false
	}
	var envelope taskContentCleanupEnvelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil || envelope.TaskContentCleanup == nil {
		return taskContentCleanupState{}, false
	}
	return *envelope.TaskContentCleanup, true
}

func originalDiagnosticJSON(raw string) string {
	if state, ok := parseTaskContentCleanupState(raw); ok {
		return state.OriginalDiagnostic
	}
	return raw
}

func (svc Service) hiddenTaskReadyToPurge(task generationdto.Task) bool {
	switch task.Status {
	case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
	default:
		return false
	}
	if task.CancellationRequestedAt != nil && task.Status != taskstate.TaskStatusCancelled {
		return false
	}
	orderID := strings.TrimSpace(task.BillingOrderID)
	if orderID == "" {
		return true
	}
	if svc.deps.Billing.GetBillingOrder == nil {
		return false
	}
	order, err := svc.deps.Billing.GetBillingOrder(svc.store, orderID)
	if err != nil || order == nil {
		return false
	}
	switch strings.TrimSpace(order.Status) {
	case billingdto.BillingStatusSettled, billingdto.BillingStatusRefunded:
		return true
	default:
		return false
	}
}

// failStaleAgentDraft 清理租约过期的草稿：提交分类走唯一规则 taskstate.ClassifySubmission，
// 非未提交一律待核对；终态写入走状态 CAS 并持久化证据，已被执行方收尾的草稿不会被覆盖。
func (svc Service) failStaleAgentDraft(task generationdto.Task, now time.Time) {
	class := taskstate.ClassifySubmission(task.Status, task.ProviderDispatchState, task.ProviderRequestID)
	review := !taskstate.DirectRefundAllowed(class, false)
	evidence := svc.baseSettlementEvidence(svc.store, &task)
	evidence.SubmissionOutcome = string(class)
	evidence.ProviderSubmitted = class == taskstate.SubmissionSubmitted
	fields := map[string]any{
		"status": taskstate.TaskStatusFailed, "completed_at": now, "lease_owner": "", "lease_expires_at": nil,
	}
	if review {
		fields["error"] = "草稿执行中断，结果待核对"
		fields["provider_dispatch_state"] = generationdto.ProviderDispatchUnknown
		evidence.Summary = "草稿执行中断，上游结果未知"
	} else {
		fields["error"] = "草稿执行中断"
		evidence.UpstreamFailed = true
	}
	fields["settlement_evidence_json"] = billingdto.EncodeSettlementEvidence(evidence)
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
			return lockErr
		}
		if err := generationrepository.NewStore(tx).CompleteAgentDraftCAS(task.ID, "", now, fields); err != nil {
			return err
		}
		if strings.TrimSpace(task.BillingOrderID) == "" || svc.deps.Billing.FinalizeTaskOutcomeInTx == nil {
			return nil
		}
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeFailed, Reason: fields["error"].(string), Review: review,
			ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if err != nil {
		if !errors.Is(err, generationrepository.ErrTaskStateConflict) {
			slog.Warn("fail stale agent draft failed", "task", task.ID, "err", err)
		}
		return
	}
	svc.afterTaskTerminalCommit(task.ID, task.Type, task.Status, taskstate.TaskStatusFailed)
}
