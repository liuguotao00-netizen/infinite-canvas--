package comfyworker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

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
		fmt.Fprintf(os.Stderr, "ComfyUI Worker 请求 %s 缺少租约令牌\n", request.ID)
		return
	}
	if replaced, err := store.replaceOutboxLease(
		request.ID,
		request.LeaseToken,
	); err != nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Worker 更新待回传结果失败（请求 %s）：%v\n", request.ID, err)
		return
	} else if replaced {
		if err := store.removeJob(request.ID); err != nil {
			fmt.Fprintf(os.Stderr, "ComfyUI Worker 更新待回传结果失败（请求 %s）：%v\n", request.ID, err)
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
		fmt.Fprintf(os.Stderr, "ComfyUI Worker 保存执行记录失败（请求 %s）：%v\n", request.ID, err)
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
				fmt.Fprintf(os.Stderr, "ComfyUI Worker 请求 %s 已由新租约接管，保留本地恢复记录\n", request.ID)
			} else {
				fmt.Fprintf(os.Stderr, "ComfyUI Worker 暂时无法确认请求 %s 的租约：%v\n", request.ID, err)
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
					fmt.Fprintf(os.Stderr, "ComfyUI Worker 保存本地检查点失败（请求 %s）：%v\n", request.ID, localErr)
				}
				return nil
			}
			if executionContext.Err() != nil {
				return executionContext.Err()
			}
			fmt.Fprintf(os.Stderr, "ComfyUI Worker 保存执行检查点失败（请求 %s），稍后重试：%v\n", request.ID, errors.Join(localErr, remoteErr))
			if !sleepContext(executionContext, time.Second) {
				return executionContext.Err()
			}
		}
	}

	var result jsonMap
	var runErr error
	dispatch := ""
	if job.PromptID == "" && checkpointState == "submitting" {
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
				result, runErr = runComfyRequestFromCheckpoint(executionContext, options, request.Payload, request.ID, job.PromptID, nil, nil)
			}
		}
	} else {
		result, runErr = runComfyRequestFromCheckpoint(
			executionContext,
			options,
			request.Payload,
			request.ID,
			job.PromptID,
			func() error {
				checkpoint.setState("submitting")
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
				dispatch = bridgeDispatchUnknown
			}
		}
	}
	cancelExecution()
	cancelLease()
	<-leaseDone
	select {
	case err := <-leaseLost:
		fmt.Fprintf(os.Stderr, "ComfyUI Worker 请求 %s 的租约已被替换：%v\n", request.ID, err)
		return
	default:
	}
	if ctx.Err() != nil {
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
		fmt.Fprintf(os.Stderr, "ComfyUI Worker 保存待回传结果失败（请求 %s）：%v\n", request.ID, err)
		return
	}
	if err := store.removeJob(request.ID); err != nil {
		fmt.Fprintf(os.Stderr, "ComfyUI Worker 删除执行记录失败（请求 %s）：%v\n", request.ID, err)
	}
}

func prepareRecovery(store *recoveryStore) {
	for _, item := range loadRecoveryFiles[outboxItem](store.outboxDir) {
		if item.RequestID == "" {
			continue
		}
		if err := store.removeJob(item.RequestID); err != nil {
			fmt.Fprintf(os.Stderr, "ComfyUI Worker 清理已完成执行记录失败（请求 %s）：%v\n", item.RequestID, err)
		}
	}
	now := time.Now().UTC()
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
				fmt.Fprintf(os.Stderr, "ComfyUI Worker 清理已完成执行记录失败（请求 %s）：%v\n", item.RequestID, err)
			}
			if item.LeaseRejected || item.Acknowledged {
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
						fmt.Fprintf(os.Stderr, "ComfyUI Worker 暂停旧租约结果失败（请求 %s）：%v\n", item.RequestID, saveErr)
					}
					continue
				}
				fmt.Fprintf(os.Stderr, "ComfyUI Worker 结果回传失败（请求 %s）：%v\n", item.RequestID, err)
				continue
			}
			if !acknowledged {
				fmt.Fprintf(os.Stderr, "ComfyUI Worker 结果尚未确认（请求 %s）\n", item.RequestID)
				continue
			}
			if err := store.acknowledgeOutboxLease(
				item.RequestID,
				stringValue(item.Body["leaseToken"]),
			); err != nil {
				fmt.Fprintf(os.Stderr, "ComfyUI Worker 保存结果确认失败（请求 %s）：%v\n", item.RequestID, err)
			}
		}
		if !sleepContext(ctx, 5*time.Second) {
			return
		}
	}
}
