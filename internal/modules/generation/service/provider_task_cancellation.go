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
	ProviderCancelUnsupported = "unsupported"
)

func DeferProviderCancellation(store *gorm.DB, task *generationdto.Task, errorText string) error {
	next := time.Now().Add(30 * time.Second)
	return generationrepository.NewStore(store).UpdateTaskProviderCancellation(task.ID, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusRequested, storagesvc.TruncateRunes(errorText, 1000), &next, nil)
}

// classifyProviderCancellation：仅声明式协议同时声明 Cancel 与 Poll 时支持取消；其余视为不支持。
func ClassifyProviderCancellation(adapter protocol.Adapter) string {
	if adapter != nil {
		meta := adapter.Metadata()
		if strings.TrimSpace(meta.Cancel) != "" && strings.TrimSpace(meta.Poll) != "" {
			return ProviderCancelDeclarative
		}
	}
	return ProviderCancelUnsupported
}
