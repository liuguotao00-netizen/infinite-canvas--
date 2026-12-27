package service

import (
	storagesvc "mfncanvas/internal/modules/storage/service"

	gorm "gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/shared/protocol"

	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"time"
)

const (
	ProviderCancellationLeaseDuration = time.Minute
	ProviderCancellationMaxAttempts   = 41
)

type ProviderCancellationOutcome string

const (
	ProviderCancellationPending   ProviderCancellationOutcome = "pending"
	ProviderCancellationConfirmed ProviderCancellationOutcome = "confirmed"
	ProviderCancellationSucceeded ProviderCancellationOutcome = "succeeded"
	ProviderCancellationFailed    ProviderCancellationOutcome = "failed"
)

const (
	ProviderCancelDeclarative = "declarative"
	// ProviderCancelPollOnly 上游不支持取消但支持查询任务状态：转为跟踪最终状态后据实结算/退款。
	ProviderCancelPollOnly    = "poll_only"
	ProviderCancelUnsupported = "unsupported"
)

func DeferProviderCancellation(store *gorm.DB, task *generationdto.Task, errorText string) error {
	next := time.Now().Add(30 * time.Second)
	return generationrepository.NewStore(store).UpdateTaskProviderCancellation(task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusRequested, storagesvc.TruncateRunes(errorText, 1000), &next, nil)
}

// classifyProviderCancellation：声明式协议同时声明 Cancel 与 Poll 时直接取消；
// 仅支持 Poll 时跟踪上游最终状态核对费用；其余视为不支持。
func ClassifyProviderCancellation(adapter protocol.Adapter) string {
	if adapter != nil {
		meta := adapter.Metadata()
		if strings.TrimSpace(meta.Cancel) != "" && strings.TrimSpace(meta.Poll) != "" {
			return ProviderCancelDeclarative
		}
		if strings.TrimSpace(meta.Poll) != "" {
			return ProviderCancelPollOnly
		}
	}
	return ProviderCancelUnsupported
}
