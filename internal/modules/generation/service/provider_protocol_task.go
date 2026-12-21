package service

import (
	"mfncanvas/internal/shared/protocol"
	"strings"
	"time"
)

func DeclarativeResultStillPending(adapter protocol.Adapter, mode, taskID string, state protocol.PollResult) error {
	stage := state.Stage
	if strings.TrimSpace(stage) == "" {
		stage = ProtocolLateResultStage
	}
	if ProtocolDetachedPolling(adapter, mode) {
		return DetachedProtocolPending(taskID, stage, state.QueueAhead, 0)
	}
	var interval time.Duration
	if adapter != nil {
		interval = DefaultDeclarativePollPolicy(mode, adapter.Metadata().PollIntervalSeconds).Interval
	}
	return ProviderStatePendingError{TaskID: taskID, Stage: stage, PollDelay: interval}
}
