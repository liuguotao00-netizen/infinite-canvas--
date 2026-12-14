package service

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/secret"
)

// mediaCheckpoint 只保存可重新下载的上游地址，不暂存文件正文。
type mediaCheckpoint struct {
	Mode           string                `json:"mode"`
	Items          []mediaCheckpointItem `json:"items"`
	StartedAt      time.Time             `json:"startedAt"`
	Attempts       int                   `json:"attempts"`
	ManualAttempts int                   `json:"manualAttempts"`
	LastManualAt   time.Time             `json:"lastManualAt"`
}

type mediaCheckpointItem struct {
	Reference protocol.MediaReference `json:"reference"`
}

type mediaRecoveryError struct {
	stage     string
	retryable bool
	cause     error
}

type mediaExecutionTaskKey struct{}

func (e *mediaRecoveryError) Error() string {
	if e == nil {
		return "作品已生成，但保存未完成"
	}
	return "作品已生成，但保存未完成：" + mediaStageLabel(e.stage)
}

func (e *mediaRecoveryError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

var mediaRecoverySlots = make(chan struct{}, 2)

var mediaRecoveryDelays = []time.Duration{15 * time.Second, time.Minute, 3 * time.Minute, 10 * time.Minute}

var errMediaRecoveryBusy = errors.New("作品保存并发已满")

func mediaCheckpointItemLimit(mode string) int {
	if mode == "image" {
		return 128
	}
	return 32
}

func mediaStageLabel(stage string) string {
	switch stage {
	case "download":
		return "下载结果失败"
	case "checkpoint":
		return "记录恢复信息失败"
	default:
		return "记录恢复信息失败"
	}
}

func mediaTaskFromContext(ctx context.Context) *model.Task {
	if ctx == nil {
		return nil
	}
	task, _ := ctx.Value(mediaExecutionTaskKey{}).(*model.Task)
	return task
}

func declarativeMediaNeedsCheckpoint(mode string, refs []protocol.MediaReference) bool {
	switch strings.TrimSpace(mode) {
	case "image", "video", "audio":
	default:
		return false
	}
	for _, ref := range refs {
		if remoteMediaURL(ref.URL) {
			return true
		}
	}
	return false
}

func remoteMediaURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") {
		return false
	}
	return true
}

func checkpointReference(ref protocol.MediaReference) protocol.MediaReference {
	ref.DataURL = ""
	return ref
}

func encodeMediaCheckpoint(checkpoint *mediaCheckpoint) (string, error) {
	data, err := json.Marshal(checkpoint)
	if err != nil {
		return "", err
	}
	return secret.Encrypt(string(data))
}

func decodeMediaCheckpoint(task *model.Task) (*mediaCheckpoint, error) {
	if task == nil || strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, errors.New("作品恢复信息无效")
	}
	plain, err := secret.Decrypt(task.MediaRecoveryJSON)
	if err != nil {
		return nil, err
	}
	var checkpoint mediaCheckpoint
	if err := json.Unmarshal([]byte(plain), &checkpoint); err != nil {
		return nil, err
	}
	if len(checkpoint.Items) == 0 || len(checkpoint.Items) > mediaCheckpointItemLimit(checkpoint.Mode) || (checkpoint.Mode != "image" && checkpoint.Mode != "video" && checkpoint.Mode != "audio") {
		return nil, errors.New("作品恢复信息无效")
	}
	return &checkpoint, nil
}

func saveDeclarativeMediaCheckpoint(task *model.Task, mode string, refs []protocol.MediaReference) error {
	if task == nil {
		return errors.New("缺少任务")
	}
	mode = strings.TrimSpace(mode)
	if len(refs) == 0 || len(refs) > mediaCheckpointItemLimit(mode) {
		return errors.New("生成结果数量超过恢复限制")
	}
	checkpoint := &mediaCheckpoint{Mode: mode, StartedAt: time.Now()}
	for _, ref := range refs {
		if len(ref.URL) > 16_384 {
			return errors.New("上游媒体地址过长")
		}
		if !remoteMediaURL(ref.URL) {
			continue
		}
		checkpoint.Items = append(checkpoint.Items, mediaCheckpointItem{Reference: checkpointReference(ref)})
	}
	if len(checkpoint.Items) == 0 {
		return errors.New("上游没有可重新下载的地址")
	}
	encoded, err := encodeMediaCheckpoint(checkpoint)
	if err != nil {
		return err
	}
	return repository.SaveTaskMediaCheckpoint(task, encoded, "download")
}

func acquireMediaRecoverySlot() error {
	select {
	case mediaRecoverySlots <- struct{}{}:
		return nil
	default:
		return errMediaRecoveryBusy
	}
}

func releaseMediaRecoverySlot() { <-mediaRecoverySlots }

func retryableMediaRecovery(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errMediaRecoveryBusy) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var upstream protocolHTTPStatusError
	if errors.As(err, &upstream) {
		return upstream.StatusCode == 429 || upstream.StatusCode == 408 || upstream.StatusCode >= 500
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "timeout") || strings.Contains(message, "超时") || strings.Contains(message, "deadline exceeded") || strings.Contains(message, "connection reset")
}

func mediaRecoveryRetryDelay(checkpoint *mediaCheckpoint, failure *mediaRecoveryError, cause error) (time.Duration, bool) {
	if checkpoint == nil || failure == nil || !failure.retryable {
		return 0, false
	}
	if errors.Is(cause, errMediaRecoveryBusy) && time.Since(checkpoint.StartedAt) < 20*time.Minute {
		return 5 * time.Second, true
	}
	if checkpoint.Attempts < len(mediaRecoveryDelays) && time.Since(checkpoint.StartedAt) < 20*time.Minute {
		delay := mediaRecoveryDelays[checkpoint.Attempts] + time.Duration(rand.IntN(5_000))*time.Millisecond
		var upstream protocolHTTPStatusError
		if errors.As(cause, &upstream) && upstream.RetryAfter > 0 {
			retryAfter := upstream.RetryAfter
			if retryAfter > 10*time.Minute {
				retryAfter = 10 * time.Minute
			}
			if retryAfter > delay {
				delay = retryAfter
			}
		}
		return delay, true
	}
	return 0, false
}

func handleMediaRecoveryFailure(task *model.Task, owner string, cause error) error {
	if task == nil {
		return cause
	}
	owner = strings.TrimSpace(owner)
	latest, err := repository.GetTask(task.ID)
	if err != nil {
		return err
	}
	if latest == nil || latest.Status != model.TaskStatusRunning || latest.LeaseOwner != owner {
		return repository.ErrTaskStateConflict
	}
	task.MediaRecoveryJSON, task.MediaStage, task.LeaseOwner, task.RouteRun = latest.MediaRecoveryJSON, latest.MediaStage, owner, latest.RouteRun
	var failure *mediaRecoveryError
	if !errors.As(cause, &failure) {
		failure = &mediaRecoveryError{stage: task.MediaStage, retryable: true, cause: cause}
	}
	if strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		checkpoint, decodeErr := decodeMediaCheckpoint(task)
		if decodeErr != nil {
			_ = repository.MarkTaskFailed(task.ID, owner, "作品恢复信息无效")
			_ = taskBilling().MarkBillingUncertain(task.BillingOrderID, "作品恢复信息无效")
			return decodeErr
		}
		if delay, ok := mediaRecoveryRetryDelay(checkpoint, failure, cause); ok {
			if !errors.Is(cause, errMediaRecoveryBusy) {
				checkpoint.Attempts++
			}
			if err := saveMediaCheckpoint(task, checkpoint, firstNonEmpty(failure.stage, "download")); err != nil {
				return err
			}
			stage := "作品已生成，保存遇到问题，正在自动恢复"
			if errors.Is(cause, errMediaRecoveryBusy) {
				stage = "作品已生成，等待保存"
			}
			return repository.DeferRunningTaskForProviderPoll(task.ID, owner, stage, delay)
		}
		if err := saveMediaCheckpoint(task, checkpoint, firstNonEmpty(failure.stage, "download")); err != nil {
			return err
		}
	}
	message := "作品已生成，但保存未完成"
	if failure != nil {
		message = failure.Error()
	}
	if err := repository.MarkTaskFailed(task.ID, owner, message); err != nil {
		return err
	}
	task.Status = model.TaskStatusFailed
	task.Error = message
	if billErr := taskBilling().MarkBillingUncertain(task.BillingOrderID, "上游已成功但作品保存失败："+message); billErr != nil {
		return errors.Join(cause, billErr)
	}
	return cause
}

func saveMediaCheckpoint(task *model.Task, checkpoint *mediaCheckpoint, stage string) error {
	encoded, err := encodeMediaCheckpoint(checkpoint)
	if err != nil {
		return err
	}
	return repository.SaveTaskMediaCheckpoint(task, encoded, stage)
}

func resumeUnifiedTaskMedia(ctx context.Context, task *model.Task, owner string) error {
	if task == nil {
		return nil
	}
	checkpoint, err := decodeMediaCheckpoint(task)
	if err != nil {
		return handleMediaRecoveryFailure(task, owner, &mediaRecoveryError{stage: "checkpoint", cause: err})
	}
	transport := protocolTransportConfig{}
	if _, input, _, _, rebuildErr := rebuildTaskProtocolExecution(ctx, task); rebuildErr == nil {
		transport = protocolTransportFromInput(input)
	}
	refs := make([]protocol.MediaReference, 0, len(checkpoint.Items))
	for _, item := range checkpoint.Items {
		refs = append(refs, item.Reference)
	}
	out, err := finishDeclarativeMediaResult(ctx, transport, checkpoint.Mode, task.ID, refs)
	if err != nil {
		return handleMediaRecoveryFailure(task, owner, err)
	}
	out = wrapDeclarativeMediaOutput(checkpoint.Mode, out)
	result, err := declarativeTaskResult(checkpoint.Mode, out, task.ProviderRequestID)
	if err != nil {
		return handleMediaRecoveryFailure(task, owner, &mediaRecoveryError{stage: "download", cause: err})
	}
	return succeedUnifiedTask(task, owner, result, 100)
}

// RecoverTaskMedia 把保存失败且仍有地址检查点的任务重新排队下载。
func RecoverTaskMedia(userID, id string) (*model.Task, error) {
	task, found, err := repository.GetTaskForUser(strings.TrimSpace(userID), strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if !found || task == nil {
		return nil, BadAuthRequest("任务不存在")
	}
	if strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, BadAuthRequest("该任务没有可恢复的作品，请先核对上游结果")
	}
	switch task.Status {
	case model.TaskStatusRunning, model.TaskStatusQueued, model.TaskStatusSucceeded:
		return task, nil
	case model.TaskStatusFailed:
	default:
		return nil, BadAuthRequest("仅保存失败的作品可以恢复")
	}
	if strings.TrimSpace(task.BillingOrderID) != "" {
		order, orderErr := repository.GetBillingOrder(task.BillingOrderID)
		if orderErr != nil {
			return nil, orderErr
		}
		if order == nil || order.UserID != task.UserID || (order.TaskID != "" && order.TaskID != task.ID) {
			return nil, BadAuthRequest("任务与计费订单归属不一致")
		}
		if order.Status == model.BillingStatusRefunded {
			return nil, BadAuthRequest("原任务已退款，不会自动重新扣费")
		}
	}
	checkpoint, err := decodeMediaCheckpoint(task)
	if err != nil {
		return nil, err
	}
	if checkpoint.ManualAttempts >= 3 {
		return nil, BadAuthRequest("已达到重试保存上限，请联系管理员核对渠道结果")
	}
	if !checkpoint.LastManualAt.IsZero() && time.Since(checkpoint.LastManualAt) < time.Minute {
		return nil, BadAuthRequest("请稍后再试，重试保存间隔至少一分钟")
	}
	checkpoint.ManualAttempts++
	checkpoint.LastManualAt = time.Now()
	checkpoint.Attempts = len(mediaRecoveryDelays)
	encoded, err := encodeMediaCheckpoint(checkpoint)
	if err != nil {
		return nil, err
	}
	if err := repository.RequeueTaskMediaRecovery(task, encoded); err != nil {
		if errors.Is(err, repository.ErrTaskStateConflict) {
			if latest, ok, readErr := repository.GetTaskForUser(task.UserID, task.ID); readErr == nil && ok && latest != nil && (latest.Status == model.TaskStatusQueued || latest.Status == model.TaskStatusRunning || latest.Status == model.TaskStatusSucceeded) {
				return latest, nil
			}
		}
		return nil, err
	}
	wakeTaskDispatcher()
	next, ok, err := repository.GetTaskForUser(task.UserID, task.ID)
	if err != nil {
		return nil, err
	}
	if !ok || next == nil {
		return nil, BadAuthRequest("任务不存在")
	}
	return next, nil
}
