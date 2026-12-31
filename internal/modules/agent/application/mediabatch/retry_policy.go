package mediabatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/kernel"
)

// RetryableSubmitError 标记提交阶段明确未建单且可安全退避重试的错误（如上游 429 限流拒绝未受理）。
type RetryableSubmitError struct {
	Message string
	Cause   error
}

func (e *RetryableSubmitError) Error() string {
	if strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "上游限流，稍后自动重试"
}

func (e *RetryableSubmitError) Unwrap() error { return e.Cause }

// ClassifyTaskFactsAutoRetry 根据媒体任务终态/错误返回的 TaskFacts 与 Billing 判定是否允许自动退避重提：
//   - 账单为 uncertain/settled/pending_review 时一律禁止自动重提（forbidRetry=true）；
//   - taskSubmitted=true、submissionOutcome 为 accepted/unknown 或显式 canRetry=false 时一律禁止自动重提；
//   - 显式携带 canRetry=true 时允许安全自动退避重提（canRetry=true）。
func ClassifyTaskFactsAutoRetry(facts, billing map[string]any, rawText string) (canRetry, forbidRetry bool) {
	if billing != nil {
		status := strings.ToLower(strings.TrimSpace(fmt.Sprint(billing["status"])))
		if status == "uncertain" || status == "settled" || status == "pending_review" {
			return false, true
		}
	}
	if len(facts) > 0 {
		if submitted, ok := facts["taskSubmitted"].(bool); ok && submitted {
			return false, true
		}
		if outcome, ok := facts["submissionOutcome"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(outcome)) {
			case "accepted", "unknown":
				return false, true
			}
		}
		if rawCanRetry, exists := facts["canRetry"]; exists {
			explicit, ok := rawCanRetry.(bool)
			if !ok || !explicit {
				return false, true
			}
			return true, false
		}
	}
	lower := strings.ToLower(strings.TrimSpace(rawText))
	if strings.Contains(lower, "uncertain") || strings.Contains(lower, "unconfirmed") || strings.Contains(lower, "result_persistence_failed") {
		return false, true
	}
	return false, false
}

// IsSafeAutoRetryFailure 判断单条批量任务失败是否属于“明确未建单/未扣费、无未知账单风险”且可自动退避重提的失败：
//   - 严格守卫免审重试上限：item.RetryCount < batch.MaxRetries 且 item.Attempts <= batch.MaxRetries；
//   - 显式 ForbidAutoRetry（如 taskFacts.canRetry=false、taskSubmitted=true 或 billing=uncertain）一律禁止自动重提；
//   - 包含 uncertain / unconfirmed / result_persistence_failed / budget_exceeded 等未知账单或预算耗尽信号一律禁止自动重提；
//   - 显式 CanAutoRetry（如 taskFacts.canRetry=true）或 429 限流拒绝未受理返回 true。
func IsSafeAutoRetryFailure(batch *agentmodel.MediaBatch, item *BatchItem, errMsg string, subErr error) bool {
	if subErr != nil && (errors.Is(subErr, context.Canceled) || errors.Is(subErr, context.DeadlineExceeded)) {
		// 上下文取消或超时无法确定上游是否已受理，禁止自动重提以防重复建单。
		return false
	}
	if batch == nil || item == nil || batch.MaxRetries <= 0 {
		return false
	}
	if item.RetryCount >= batch.MaxRetries || item.Attempts > batch.MaxRetries {
		return false
	}
	if item.ForbidAutoRetry {
		return false
	}
	combined := strings.ToLower(strings.TrimSpace(errMsg))
	if subErr != nil {
		combined = strings.ToLower(strings.TrimSpace(combined + " " + subErr.Error()))
	}
	for _, unsafeToken := range []string{
		"uncertain", "unconfirmed", "result_persistence_failed", "result_unknown",
		"budget_exceeded", "agent_budget_exceeded", "insufficient",
	} {
		if strings.Contains(combined, unsafeToken) {
			return false
		}
	}
	if item.CanAutoRetry {
		return true
	}
	var retrySubmitErr *RetryableSubmitError
	if subErr != nil && errors.As(subErr, &retrySubmitErr) {
		return true
	}
	var appErr *kernel.AppError
	if subErr != nil && errors.As(subErr, &appErr) && appErr != nil {
		if appErr.Status == 429 {
			return true
		}
	}
	for _, rateToken := range []string{
		"429", "rate_limit", "rate limit", "too_many_requests", "too many requests",
		"限流", "频率超限", "请求过于频繁",
	} {
		if strings.Contains(combined, rateToken) {
			return true
		}
	}
	return false
}

// retryBackoff 计算第 retryCount 次（从 1 开始）自动退避时长：第 1 次 2500ms、第 2 次 5000ms（指数退避）。
func (r *Runner) retryBackoff(retryCount int) time.Duration {
	base := r.retryBackoffBase
	if base <= 0 {
		base = DefaultRetryBackoffBase
	}
	if retryCount <= 1 {
		return base
	}
	shift := retryCount - 1
	if shift > 4 {
		shift = 4
	}
	return base * time.Duration(1<<shift)
}

func (r *Runner) scheduleItemAutoRetry(item *BatchItem, errMsg string, now time.Time) {
	if item == nil {
		return
	}
	item.RetryCount++
	retryAt := now.Add(r.retryBackoff(item.RetryCount))
	item.Status = agentdto.MediaBatchItemPending
	item.NextRetryAt = &retryAt
	item.TaskID = ""
	item.ClientTaskID = ""
	item.Error = strings.TrimSpace(errMsg)
	item.CanAutoRetry = false
	item.ForbidAutoRetry = false
	item.UpdatedAt = now
}

// earliestPendingRetryWait 返回批次中所有处于退避冷却期（Status=="pending" && NextRetryAt != nil）条目的最近剩余等待时长；
// 若已到期则返回极短触发间隔（5ms），若无退避条目则返回 0。
func earliestPendingRetryWait(items []BatchItem, now time.Time) time.Duration {
	var earliest time.Duration
	for i := range items {
		if items[i].Status != agentdto.MediaBatchItemPending || items[i].NextRetryAt == nil {
			continue
		}
		rem := items[i].NextRetryAt.Sub(now)
		if rem <= 0 {
			return 5 * time.Millisecond
		}
		if earliest == 0 || rem < earliest {
			earliest = rem
		}
	}
	return earliest
}

func effectiveRunnerWait(periodic, retryWait time.Duration) time.Duration {
	if retryWait > 0 && (periodic <= 0 || retryWait < periodic) {
		return retryWait
	}
	return periodic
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
