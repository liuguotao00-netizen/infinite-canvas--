package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	bridgeLeaseRenewInterval = 30 * time.Second
	// bridgeDispatch* 是回传服务端的派发/执行结果标记，与服务端 workflows/taskstate 契约对齐。
	bridgeDispatchUnknown                 = "unknown"
	bridgeDispatchRejected                = "rejected"
	bridgeDispatchUpstreamFailed          = "upstream_failed"
	bridgeDispatchResultPersistenceFailed = "result_persistence_failed"
)

var (
	errLeaseRejected = errors.New("Bridge 租约续期未被接受")
	errLeaseExpired  = errors.New("Bridge 租约已到期")
)

type leaseResponse struct {
	Accepted       bool      `json:"accepted"`
	LeaseExpiresAt time.Time `json:"leaseExpiresAt"`
}

type resultResponse struct {
	Acknowledged bool `json:"acknowledged"`
}

type promptCheckpoint struct {
	mu       sync.RWMutex
	state    string
	promptID string
}

func (value *promptCheckpoint) setState(state string) {
	value.mu.Lock()
	value.state = state
	value.mu.Unlock()
}

func (value *promptCheckpoint) set(promptID string) {
	value.mu.Lock()
	value.state = "submitted"
	value.promptID = promptID
	value.mu.Unlock()
}

func (value *promptCheckpoint) get() jsonMap {
	value.mu.RLock()
	state := value.state
	promptID := value.promptID
	value.mu.RUnlock()
	if state == "" && promptID == "" {
		return nil
	}
	checkpoint := jsonMap{}
	if state != "" {
		checkpoint["state"] = state
	}
	if promptID != "" {
		checkpoint["promptId"] = promptID
	}
	return checkpoint
}

func updateLease(
	ctx context.Context,
	options bridgeOptions,
	request bridgeRequest,
	checkpoint jsonMap,
) (leaseResponse, error) {
	body := jsonMap{
		"requestId":  request.ID,
		"leaseToken": request.LeaseToken,
	}
	if len(checkpoint) > 0 {
		body["checkpoint"] = checkpoint
	}
	var response leaseResponse
	err := requestBridgeJSONContext(
		ctx,
		options,
		http.MethodPost,
		options.Server+"/api/bridge/comfy/lease",
		body,
		&response,
	)
	if err != nil {
		return leaseResponse{}, err
	}
	if !response.Accepted {
		return leaseResponse{}, errLeaseRejected
	}
	return response, nil
}

func leaseWasReplaced(err error) bool {
	var responseErr *bridgeResponseError
	return errors.Is(err, errLeaseRejected) ||
		(errors.As(err, &responseErr) &&
			(responseErr.StatusCode == http.StatusConflict ||
				responseErr.StatusCode == http.StatusNotFound ||
				responseErr.StatusCode == http.StatusUnauthorized))
}

func renewLeaseLoop(
	ctx context.Context,
	options bridgeOptions,
	request bridgeRequest,
	checkpoint *promptCheckpoint,
	onReplaced func(error),
	done chan<- struct{},
) {
	defer close(done)
	deadline := request.LeaseExpiresAt
	if deadline.IsZero() || !time.Now().Before(deadline) {
		onReplaced(errLeaseExpired)
		return
	}
	ticker := time.NewTicker(bridgeLeaseRenewInterval)
	defer ticker.Stop()
	leaseTimer := time.NewTimer(time.Until(deadline))
	defer leaseTimer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-leaseTimer.C:
			onReplaced(errLeaseExpired)
			return
		case <-ticker.C:
			renewContext, cancel := context.WithDeadline(ctx, deadline)
			response, err := updateLease(
				renewContext,
				options,
				request,
				checkpoint.get(),
			)
			cancel()
			if err == nil {
				if !response.LeaseExpiresAt.After(time.Now()) {
					onReplaced(errLeaseExpired)
					return
				}
				deadline = response.LeaseExpiresAt
				if !leaseTimer.Stop() {
					select {
					case <-leaseTimer.C:
					default:
					}
				}
				leaseTimer.Reset(time.Until(deadline))
				continue
			}
			if ctx.Err() != nil {
				return
			}
			if leaseWasReplaced(err) {
				onReplaced(err)
				return
			}
			if !time.Now().Before(deadline) {
				onReplaced(errors.Join(errLeaseExpired, err))
				return
			}
			fmt.Fprintf(
				os.Stderr,
				"ComfyUI Bridge 租约续期失败（请求 %s）：%v\n",
				request.ID,
				err,
			)
		}
	}
}

func executeDurableRequest(
	ctx context.Context,
	options bridgeOptions,
	store *recoveryStore,
	request bridgeRequest,
) {
	if ctx.Err() != nil {
		return
	}
	if request.LeaseToken == "" {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 请求 %s 缺少租约令牌\n", request.ID)
		return
	}
	if replaced, err := store.replaceOutboxLease(
		request.ID,
		request.LeaseToken,
	); err != nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 更新待回传结果失败（请求 %s）：%v\n", request.ID, err)
		return
	} else if replaced {
		if err := store.removeJob(request.ID); err != nil {
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge 更新待回传结果失败（请求 %s）：%v\n", request.ID, err)
		}
		return
	}

	job := durableJob{Request: request, CreatedAt: time.Now()}
	if existing, err := store.loadJob(request.ID); err == nil {
		job.CreatedAt = existing.CreatedAt
		job.PromptID = existing.PromptID
	}
	if job.PromptID == "" {
		job.PromptID = checkpointPromptID(request.Checkpoint)
	}
	job.Request = request
	if err := store.saveJob(job); err != nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 保存执行记录失败（请求 %s）：%v\n", request.ID, err)
		return
	}

	checkpointState := stringValue(request.Checkpoint["state"])
	if job.PromptID != "" {
		checkpointState = "submitted"
	}
	checkpoint := &promptCheckpoint{state: checkpointState, promptID: job.PromptID}
	if request.LeaseExpiresAt.IsZero() ||
		!time.Now().Before(request.LeaseExpiresAt) {
		renewed, err := updateLease(
			ctx,
			options,
			request,
			checkpoint.get(),
		)
		if err == nil {
			request.LeaseExpiresAt = renewed.LeaseExpiresAt
			job.Request = request
			_ = store.saveJob(job)
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if leaseWasReplaced(err) {
				fmt.Fprintf(os.Stderr, "ComfyUI Bridge 请求 %s 已由新租约接管，保留本地恢复记录\n", request.ID)
			} else {
				fmt.Fprintf(os.Stderr, "ComfyUI Bridge 暂时无法确认请求 %s 的租约：%v\n", request.ID, err)
			}
			return
		}
	}

	executionContext, cancelExecution := context.WithCancel(ctx)
	leaseContext, cancelLease := context.WithCancel(ctx)
	leaseDone := make(chan struct{})
	leaseLost := make(chan error, 1)
	reportLeaseLoss := func(err error) {
		select {
		case leaseLost <- err:
		default:
		}
		cancelExecution()
	}
	go renewLeaseLoop(
		leaseContext,
		options,
		request,
		checkpoint,
		reportLeaseLoss,
		leaseDone,
	)

	syncCheckpoint := func(saveLocal bool) error {
		for {
			var localErr error
			if saveLocal {
				localErr = store.saveJob(job)
			}
			_, remoteErr := updateLease(executionContext, options, request, checkpoint.get())
			if leaseWasReplaced(remoteErr) {
				reportLeaseLoss(remoteErr)
				return remoteErr
			}
			if remoteErr == nil {
				if localErr != nil {
					fmt.Fprintf(os.Stderr, "ComfyUI Bridge 保存本地检查点失败（请求 %s）：%v\n", request.ID, localErr)
				}
				return nil
			}
			if executionContext.Err() != nil {
				return executionContext.Err()
			}
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge 保存执行检查点失败（请求 %s），稍后重试：%v\n", request.ID, errors.Join(localErr, remoteErr))
			if !sleepContext(executionContext, time.Second) {
				return executionContext.Err()
			}
		}
	}

	var result jsonMap
	var runErr error
	dispatch := ""
	if job.PromptID == "" && checkpointState == "submitting" {
		// 提交 ComfyUI 期间中断且未拿到 prompt_id：先按原幂等键（稳定 client_id/请求 ID）查询 ComfyUI 队列与历史核对；
		// 查到则沿用原任务继续等待结果；查不到或查询失败则回传 failed + dispatch=unknown，绝不换键重发或自动退款。
		promptID, recoverErr := recoverSubmittedPromptID(executionContext, options.Comfy, request.ID)
		switch {
		case recoverErr != nil:
			runErr = fmt.Errorf("Bridge 在提交 ComfyUI 任务期间中断，核对 ComfyUI 提交结果失败；未自动重发，费用待核对：%w", recoverErr)
			dispatch = bridgeDispatchUnknown
		case promptID == "":
			runErr = errors.New("Bridge 在提交 ComfyUI 任务期间中断，无法确认 ComfyUI 是否已受理；未自动重发，费用待核对")
			dispatch = bridgeDispatchUnknown
		default:
			job.PromptID = promptID
			checkpoint.set(promptID)
			job.Request.Checkpoint = checkpoint.get()
			if err := syncCheckpoint(true); err != nil {
				runErr = fmt.Errorf("保存 ComfyUI prompt_id 失败：%w", err)
			} else {
				result, runErr = runComfyRequestFromCheckpoint(executionContext, options, store, request.Payload, request.ID, job.PromptID, nil, nil)
			}
		}
	} else {
		result, runErr = runComfyRequestFromCheckpoint(
			executionContext,
			options,
			store,
			request.Payload,
			request.ID,
			job.PromptID,
			func() error {
				checkpoint.setState("submitting")
				// 本地也持久化 submitting 检查点，进程重启后可先查询 ComfyUI 核对而无需重发。
				job.Request.Checkpoint = checkpoint.get()
				return syncCheckpoint(true)
			},
			func(promptID string) error {
				job.PromptID = promptID
				checkpoint.set(promptID)
				job.Request.Checkpoint = checkpoint.get()
				return syncCheckpoint(true)
			},
		)
		if runErr != nil {
			var unknownErr *submissionUnknownError
			var rejectedErr *submissionRejectedError
			var upstreamErr *upstreamFailedError
			switch {
			case errors.As(runErr, &unknownErr):
				dispatch = bridgeDispatchUnknown
				runErr = fmt.Errorf("ComfyUI 提交/执行结果未知；未自动重发，费用待核对：%w", unknownErr.cause)
			case errors.As(runErr, &rejectedErr):
				dispatch = bridgeDispatchRejected
			case errors.As(runErr, &upstreamErr):
				dispatch = bridgeDispatchUpstreamFailed
			case strings.TrimSpace(job.PromptID) != "":
				// 已获得 promptID 后的任意未分类错误（如产物拉取断连/解析异常）不得按确认未受理或确认上游失败退款。
				dispatch = bridgeDispatchUnknown
			}
		}
	}
	cancelExecution()
	cancelLease()
	<-leaseDone
	select {
	case err := <-leaseLost:
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 请求 %s 的租约已被替换：%v\n", request.ID, err)
		return
	default:
	}
	if ctx.Err() != nil {
		// 进程优雅关停中断执行：保留 durableJob 等待重启后通过检查点无损恢复，不误写失败终态。
		return
	}

	body := jsonMap{
		"requestId":  request.ID,
		"leaseToken": request.LeaseToken,
		"status":     "succeeded",
	}
	resultTooLarge := false
	if runErr != nil {
		body["status"] = "failed"
		body["error"] = runErr.Error()
		if dispatch != "" {
			body["dispatch"] = dispatch
		}
	} else {
		resultJSON, resultErr := json.Marshal(result)
		if resultErr != nil {
			body["status"] = "failed"
			body["error"] = "Bridge 结果格式无效"
			body["dispatch"] = bridgeDispatchResultPersistenceFailed
		} else {
			body["result"] = result
			resultTooLarge = len(resultJSON) > 128<<20
		}
	}
	bodyJSON, bodyErr := json.Marshal(body)
	if bodyErr != nil {
		delete(body, "result")
		body["status"] = "failed"
		body["error"] = "Bridge 结果格式无效"
		body["dispatch"] = bridgeDispatchResultPersistenceFailed
	} else if resultTooLarge || len(bodyJSON) > 129<<20 {
		delete(body, "result")
		body["status"] = "failed"
		body["error"] = "artifact_size_exceeded: 多个产物合计超过 128MB"
		body["dispatch"] = bridgeDispatchResultPersistenceFailed
	}
	item := outboxItem{
		RequestID: request.ID,
		Body:      body,
		CreatedAt: time.Now(),
	}
	if err := store.saveOutbox(item); err != nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 保存待回传结果失败（请求 %s）：%v\n", request.ID, err)
		return
	}
	if err := store.removeJob(request.ID); err != nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 删除执行记录失败（请求 %s）：%v\n", request.ID, err)
	}
}

func checkpointPromptID(checkpoint jsonMap) string {
	return firstNonEmpty(
		stringValue(checkpoint["promptId"]),
		stringValue(checkpoint["prompt_id"]),
	)
}

// recoverSubmittedPromptID 按原提交幂等键（稳定 client_id / extra_data 中的请求 ID）查询 ComfyUI 队列与历史，
// 核对中断在 submitting 状态的提交是否已被 ComfyUI 受理；查询失败与未命中均返回空 ID（调用方按结果未知处理）。
func recoverSubmittedPromptID(ctx context.Context, comfy, requestID string) (string, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return "", errors.New("缺少提交幂等键")
	}
	root := strings.TrimRight(comfy, "/")
	var queueErr error
	var queue jsonMap
	if err := requestComfyJSONContext(ctx, http.MethodGet, root+"/queue", nil, &queue); err != nil {
		queueErr = err
	} else {
		for _, key := range []string{"queue_running", "queue_pending"} {
			for _, item := range sliceValue(queue[key]) {
				if promptID := promptIDFromQueueItem(item, requestID); promptID != "" {
					return promptID, nil
				}
			}
		}
	}
	var historyErr error
	var history jsonMap
	if err := requestComfyJSONContext(ctx, http.MethodGet, root+"/history", nil, &history); err != nil {
		historyErr = err
	} else if promptID := promptIDFromHistory(history, requestID); promptID != "" {
		return promptID, nil
	}
	if queueErr != nil && historyErr != nil {
		return "", errors.Join(queueErr, historyErr)
	}
	return "", nil
}

func promptIDFromQueueItem(raw any, requestID string) string {
	if !promptSlotMatchesRequest(raw, requestID) {
		return ""
	}
	if slots := sliceValue(raw); len(slots) >= 2 {
		return stringValue(slots[1])
	}
	item, ok := mapValue(raw)
	if !ok {
		return ""
	}
	return firstNonEmpty(stringValue(item["prompt_id"]), stringValue(item["promptId"]))
}

func promptIDFromHistory(history jsonMap, requestID string) string {
	for promptID, raw := range history {
		entry, ok := mapValue(raw)
		if !ok {
			continue
		}
		if prompt, exists := entry["prompt"]; exists && promptSlotMatchesRequest(prompt, requestID) {
			if slots := sliceValue(prompt); len(slots) >= 2 {
				if id := stringValue(slots[1]); id != "" {
					return id
				}
			}
			if strings.TrimSpace(promptID) != "" {
				return strings.TrimSpace(promptID)
			}
		}
		if promptExtraMatches(entry["extra_data"], requestID) || promptExtraMatches(entry, requestID) {
			if strings.TrimSpace(promptID) != "" {
				return strings.TrimSpace(promptID)
			}
		}
	}
	return ""
}

// promptSlotMatchesRequest 识别 ComfyUI 队列/历史项是否属于原提交：
// 队列项为 [number, prompt_id, prompt, extra_data, outputs]，历史项常把同结构放在 prompt 字段。
func promptSlotMatchesRequest(raw any, requestID string) bool {
	if slots := sliceValue(raw); len(slots) >= 4 {
		if promptExtraMatches(slots[3], requestID) {
			return true
		}
	}
	item, ok := mapValue(raw)
	if !ok {
		return false
	}
	return promptExtraMatches(item["extra_data"], requestID) || promptExtraMatches(item, requestID)
}

func promptExtraMatches(raw any, requestID string) bool {
	item, ok := mapValue(raw)
	if !ok {
		return false
	}
	for _, key := range []string{"client_id", "clientId", "mfncanvas_request_id", "requestId"} {
		if strings.TrimSpace(stringValue(item[key])) == requestID {
			return true
		}
	}
	return false
}

func prepareRecovery(store *recoveryStore) {
	for _, item := range loadRecoveryFiles[outboxItem](store.outboxDir) {
		if item.RequestID == "" {
			continue
		}
		if err := store.removeJob(item.RequestID); err != nil {
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge 清理已完成执行记录失败（请求 %s）：%v\n", item.RequestID, err)
		}
	}
	now := time.Now().UTC()
	store.cleanupExpiredOutputs(now, defaultLocalOutputTTL, defaultLocalOutputMaxCount)
	store.cleanupRejectedOutbox(now, defaultRejectedOutboxTTL, defaultRejectedOutboxMaxCount)
}

func resumeDurableJobs(ctx context.Context, options bridgeOptions, store *recoveryStore) {
	for _, job := range loadRecoveryFiles[durableJob](store.jobsDir) {
		if ctx.Err() != nil {
			return
		}
		if job.Request.ID == "" || store.hasOutbox(job.Request.ID) {
			continue
		}
		if job.PromptID == "" && stringValue(job.Request.Checkpoint["state"]) != "submitting" {
			// A request without a durable prompt_id must be reclaimed before it can
			// safely proceed. Interrupted submitting checkpoints are resumed by
			// querying ComfyUI queue/history with the original idempotency key first.
			continue
		}
		executeDurableRequest(ctx, options, store, job.Request)
	}
}

func submitResult(
	ctx context.Context,
	options bridgeOptions,
	body jsonMap,
) (bool, error) {
	var response resultResponse
	err := requestBridgeJSONContext(
		ctx,
		options,
		http.MethodPost,
		options.Server+"/api/bridge/comfy/result",
		body,
		&response,
	)
	if err != nil {
		return false, err
	}
	return response.Acknowledged, nil
}

func outboxLoop(ctx context.Context, options bridgeOptions, store *recoveryStore) {
	for ctx.Err() == nil {
		items := loadRecoveryFiles[outboxItem](store.outboxDir)
		for _, item := range items {
			if ctx.Err() != nil {
				return
			}
			if item.RequestID == "" || len(item.Body) == 0 {
				continue
			}
			if err := store.removeJob(item.RequestID); err != nil {
				fmt.Fprintf(os.Stderr, "ComfyUI Bridge 清理已完成执行记录失败（请求 %s）：%v\n", item.RequestID, err)
			}
			if item.LeaseRejected {
				continue
			}
			if item.Acknowledged {
				continue
			}
			acknowledged, err := submitResult(ctx, options, item.Body)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				if leaseWasReplaced(err) {
					if saveErr := store.rejectOutboxLease(
						item.RequestID,
						stringValue(item.Body["leaseToken"]),
					); saveErr != nil {
						fmt.Fprintf(os.Stderr, "ComfyUI Bridge 暂停旧租约结果失败（请求 %s）：%v\n", item.RequestID, saveErr)
					}
					continue
				}
				fmt.Fprintf(os.Stderr, "ComfyUI Bridge 结果回传失败（请求 %s）：%v\n", item.RequestID, err)
				continue
			}
			if !acknowledged {
				fmt.Fprintf(os.Stderr, "ComfyUI Bridge 结果尚未确认（请求 %s）\n", item.RequestID)
				continue
			}
			if err := store.acknowledgeOutboxLease(
				item.RequestID,
				stringValue(item.Body["leaseToken"]),
			); err != nil {
				fmt.Fprintf(os.Stderr, "ComfyUI Bridge 保存结果确认失败（请求 %s）：%v\n", item.RequestID, err)
			}
		}
		if !sleepContext(ctx, 5*time.Second) {
			return
		}
	}
}
