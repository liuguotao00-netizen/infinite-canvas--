package service

import (
	gorm "gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"

	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/secret"
	"mfncanvas/internal/shared/protocol"

	"strings"
	"time"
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
	// ActorID 与 ActorRole 记录发起补扣决策的管理员身份，供后台媒体恢复成功时同事务补扣与审计。
	ActorID   string `json:"actorId,omitempty"`
	ActorRole string `json:"actorRole,omitempty"`
}

const (
	RefundedBillingCharge = "charge"
	RefundedBillingWaive  = "waive"
)

type mediaCheckpointItem struct {
	Reference  protocol.MediaReference `json:"reference"`
	TempName   string                  `json:"tempName,omitempty"`
	ResourceID string                  `json:"resourceId,omitempty"`
}

type MediaRecoveryError struct {
	Stage     string
	Retryable bool
	Cause     error
}

type MediaExecutionTaskKey struct{}

func (e *MediaRecoveryError) Error() string {
	if e == nil {
		return "作品已生成，但保存未完成"
	}
	return "作品已生成，但保存未完成：" + mediaStageLabel(e.Stage)
}

func (e *MediaRecoveryError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// MediaExecution 携带任务上下文与当前领取租约 owner，供发送前 sending CAS 与媒体恢复并发槽使用。
type MediaExecution struct {
	Task       *generationdto.Task
	LeaseOwner string
	Try        func() func()
}

func MediaRecoveryDelays() []time.Duration {
	return []time.Duration{15 * time.Second, time.Minute, 3 * time.Minute, 10 * time.Minute}
}

var ErrMediaRecoveryBusy = errors.New("作品保存并发已满")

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

func MediaTaskFromContext(ctx context.Context) *generationdto.Task {
	if ctx == nil {
		return nil
	}
	execution, _ := ctx.Value(MediaExecutionTaskKey{}).(MediaExecution)
	task := execution.Task
	return task
}

func DeclarativeMediaNeedsCheckpoint(mode string, refs []protocol.MediaReference) bool {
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

func EncodeMediaCheckpoint(checkpoint *mediaCheckpoint) (string, error) {
	data, err := json.Marshal(checkpoint)
	if err != nil {
		return "", err
	}
	return secret.EncryptFor(secret.DomainGenerationMediaRecovery, string(data))
}

func DecodeMediaCheckpoint(task *generationdto.Task) (*mediaCheckpoint, error) {
	if task == nil || strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, errors.New("作品恢复信息无效")
	}
	plain, err := secret.DecryptFor(secret.DomainGenerationMediaRecovery, task.MediaRecoveryJSON)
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

func SaveDeclarativeMediaCheckpoint(store *gorm.DB, task *generationdto.Task, mode string, refs []protocol.MediaReference) error {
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
	encoded, err := EncodeMediaCheckpoint(checkpoint)
	if err != nil {
		return err
	}
	return generationrepository.NewStore(store).SaveTaskMediaCheckpoint(task, encoded, "download")
}

func retryableMediaRecovery(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrMediaRecoveryBusy) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var upstream ProtocolHTTPStatusError
	if errors.As(err, &upstream) {
		return upstream.StatusCode == 429 || upstream.StatusCode == 408 || upstream.StatusCode >= 500
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "timeout") || strings.Contains(message, "超时") || strings.Contains(message, "deadline exceeded") || strings.Contains(message, "connection reset")
}

func MediaRecoveryRetryDelay(checkpoint *mediaCheckpoint, failure *MediaRecoveryError, cause error) (time.Duration, bool) {
	if checkpoint == nil || failure == nil || !failure.Retryable {
		return 0, false
	}
	if errors.Is(cause, ErrMediaRecoveryBusy) && time.Since(checkpoint.StartedAt) < 20*time.Minute {
		return 5 * time.Second, true
	}
	if checkpoint.Attempts < len(MediaRecoveryDelays()) && time.Since(checkpoint.StartedAt) < 20*time.Minute {
		delay := MediaRecoveryDelays()[checkpoint.Attempts] + time.Duration(rand.IntN(5_000))*time.Millisecond
		var upstream ProtocolHTTPStatusError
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
