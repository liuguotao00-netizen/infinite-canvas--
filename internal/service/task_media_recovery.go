package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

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
	// RefundedBilling 是管理员恢复已退款订单时的计费决定：charge 补扣，waive 免除。
	// 为空时，已退款订单交付成功后也不会自动补扣。
	RefundedBilling string `json:"refundedBilling,omitempty"`
}

const (
	refundedBillingCharge = "charge"
	refundedBillingWaive  = "waive"
)

type mediaCheckpointItem struct {
	Reference  protocol.MediaReference `json:"reference"`
	TempName   string                  `json:"tempName,omitempty"`
	ResourceID string                  `json:"resourceId,omitempty"`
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
		checkpoint.Items = append(checkpoint.Items, mediaCheckpointItem{
			Reference:  checkpointReference(ref),
			ResourceID: strings.TrimSpace(ref.ID),
		})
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
	out, err := finishDeclarativeMediaResult(ctx, transport, checkpoint.Mode, refs)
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

// AdminRecoverTaskMedia 由管理员把“作品已生成但保存失败”的任务重新排队保存。
// 与用户重试不同：不受手动次数限制，重新给满自动重试窗口，并且可以处理已退款订单。
// 订单已退款时必须明确选择补扣（charge）或免除（waive）。用户恢复不会重新扣费。
func AdminRecoverTaskMedia(actor model.AuthUser, logID, refundedBilling string) (*model.Task, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	logItem, err := repository.GetAICallLog(strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if logItem == nil || strings.TrimSpace(logItem.TaskID) == "" {
		return nil, BadAuthRequest("该请求没有关联任务")
	}
	task, err := repository.GetTask(logItem.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, BadAuthRequest("任务不存在")
	}
	if task.UserID != logItem.UserID {
		return nil, BadAuthRequest("请求与任务归属不一致")
	}
	if strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, BadAuthRequest("该任务没有作品恢复信息，请改用查询上游或 URL 转存")
	}
	switch task.Status {
	case model.TaskStatusQueued, model.TaskStatusRunning, model.TaskStatusSucceeded:
		return task, nil
	case model.TaskStatusFailed:
	default:
		return nil, BadAuthRequest("仅保存失败的作品可以恢复")
	}
	refundedBilling = strings.TrimSpace(refundedBilling)
	if strings.TrimSpace(task.BillingOrderID) != "" {
		order, orderErr := repository.GetBillingOrder(task.BillingOrderID)
		if orderErr != nil {
			return nil, orderErr
		}
		if order == nil || order.UserID != task.UserID || (order.TaskID != "" && order.TaskID != task.ID) {
			return nil, BadAuthRequest("任务与计费订单归属不一致")
		}
		action, actionErr := adminRefundedBillingAction(order.Status, refundedBilling)
		if actionErr != nil {
			return nil, actionErr
		}
		refundedBilling = action
	} else {
		refundedBilling = ""
	}
	checkpoint, err := decodeMediaCheckpoint(task)
	if err != nil {
		return nil, err
	}
	checkpoint.Attempts = 0
	checkpoint.StartedAt = time.Now()
	checkpoint.RefundedBilling = refundedBilling
	encoded, err := encodeMediaCheckpoint(checkpoint)
	if err != nil {
		return nil, err
	}
	if err := repository.RequeueTaskMediaRecovery(task, encoded); err != nil {
		if errors.Is(err, repository.ErrTaskStateConflict) {
			if latest, readErr := repository.GetTask(task.ID); readErr == nil && latest != nil && (latest.Status == model.TaskStatusQueued || latest.Status == model.TaskStatusRunning || latest.Status == model.TaskStatusSucceeded) {
				return latest, nil
			}
			return nil, BadAuthRequest("任务状态已变化，请刷新后重试")
		}
		return nil, err
	}
	next, err := repository.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	if next == nil {
		return nil, BadAuthRequest("任务不存在")
	}
	wakeTaskDispatcher()
	return next, nil
}

func adminRefundedBillingAction(orderStatus, requested string) (string, error) {
	if orderStatus != model.BillingStatusRefunded {
		return "", nil
	}
	switch strings.TrimSpace(requested) {
	case refundedBillingCharge, refundedBillingWaive:
		return strings.TrimSpace(requested), nil
	default:
		return "", BadAuthRequest("原订单已退款，请选择恢复后补扣或免除扣费")
	}
}

func mediaStagingDir() string {
	return filepath.Join(filepath.Dir(localStorageDataDir()), "media-staging")
}

func mediaTempPath(name string) string {
	name = strings.TrimSpace(name)
	if !strings.HasPrefix(name, "result-") || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) {
		return ""
	}
	return filepath.Join(mediaStagingDir(), name)
}

func stageTaskMediaBytes(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("作品内容为空")
	}
	name := "result-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	dir := mediaStagingDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o640); err != nil {
		return "", err
	}
	return name, nil
}

func materializeStagedMedia(taskID, tempName string, data []byte) (string, error) {
	taskID = strings.TrimSpace(taskID)
	tempName = strings.TrimSpace(tempName)
	if taskID == "" || mediaTempPath(tempName) == "" {
		return "", errors.New("暂存作品无效")
	}
	key := "tasks/" + taskID + "/" + tempName
	if err := putLocalObject(key, data); err != nil {
		return "", err
	}
	return key, nil
}

func removeStagedMedia(name string) {
	if path := mediaTempPath(name); path != "" {
		_ = os.Remove(path)
	}
}

func readStagedOrStoredMedia(item mediaCheckpointItem) ([]byte, string, bool) {
	if id := strings.TrimSpace(item.ResourceID); id != "" {
		if path, err := localObjectPath(id); err == nil {
			if data, readErr := os.ReadFile(path); readErr == nil && len(data) > 0 && len(data) <= maxProtocolResponseBytes {
				return data, id, true
			}
		}
	}
	if path := mediaTempPath(item.TempName); path != "" {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 && len(data) <= maxProtocolResponseBytes {
			return data, item.ResourceID, true
		}
	}
	return nil, "", false
}

func mediaItemFromCheckpoint(task *model.Task, rawURL string) (map[string]interface{}, bool) {
	if task == nil || strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, false
	}
	checkpoint, err := decodeMediaCheckpoint(task)
	if err != nil {
		return nil, false
	}
	rawURL = strings.TrimSpace(rawURL)
	for _, item := range checkpoint.Items {
		if strings.TrimSpace(item.Reference.URL) != rawURL {
			continue
		}
		data, resourceID, ok := readStagedOrStoredMedia(item)
		if !ok {
			return nil, false
		}
		mimeType := strings.TrimSpace(item.Reference.MIMEType)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		result := map[string]interface{}{
			"dataUrl":  "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data),
			"url":      item.Reference.URL,
			"mimeType": mimeType,
			"bytes":    len(data),
		}
		if resourceID != "" {
			result["resourceId"] = resourceID
		}
		if item.TempName != "" && resourceID == "" {
			result["tempName"] = item.TempName
		}
		return result, true
	}
	return nil, false
}

func rememberRecoveredMedia(task *model.Task, items []interface{}) {
	if task == nil || strings.TrimSpace(task.MediaRecoveryJSON) == "" || len(items) == 0 {
		return
	}
	checkpoint, err := decodeMediaCheckpoint(task)
	if err != nil {
		return
	}
	changed := false
	for index := range checkpoint.Items {
		targetURL := strings.TrimSpace(checkpoint.Items[index].Reference.URL)
		for _, raw := range items {
			item, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			if mapString(item, "url") != targetURL && mapString(item, "dataUrl") != targetURL {
				continue
			}
			if id := strings.TrimSpace(mapString(item, "resourceId")); id != "" {
				checkpoint.Items[index].ResourceID = id
				if name := checkpoint.Items[index].TempName; name != "" {
					removeStagedMedia(name)
				}
				checkpoint.Items[index].TempName = ""
				changed = true
			} else if name := strings.TrimSpace(mapString(item, "tempName")); name != "" && checkpoint.Items[index].TempName != name {
				checkpoint.Items[index].TempName = name
				changed = true
			}
			break
		}
	}
	if !changed {
		return
	}
	_ = saveMediaCheckpoint(task, checkpoint, firstNonEmpty(task.MediaStage, "download"))
}
