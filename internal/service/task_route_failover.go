package service

import (
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// trySwitchUnifiedTaskRoute 在尚未拿到上游任务 ID 的失败上尝试换下一条供应线路。
// 已派发/已有 ProviderRequestID 时不换路，避免双扣费。
func trySwitchUnifiedTaskRoute(task *model.Task, owner string, cause error) bool {
	if task == nil || strings.TrimSpace(task.LogicalModelID) == "" || strings.TrimSpace(task.LogicalModelRevisionID) == "" {
		return false
	}
	if strings.TrimSpace(task.ProviderRequestID) != "" {
		return false
	}
	if cause == nil {
		return false
	}
	attempts, err := repository.ListRouteAttempts(task.ID, task.RouteRun)
	if err != nil {
		return false
	}
	used := map[string]bool{}
	for _, attempt := range attempts {
		if id := strings.TrimSpace(attempt.ChannelModelID); id != "" {
			used[id] = true
		}
		if attempt.ID != "" {
			attempt.Status = "failed"
			attempt.DispatchState = "rejected_no_job"
			attempt.FailureMessage = truncateRune(cause.Error(), 1000)
			now := time.Now()
			attempt.CompletedAt = &now
			_ = repository.UpdateRouteAttempt(&attempt)
		}
	}
	routes, err := repository.ListLogicalModelRoutes(task.LogicalModelRevisionID)
	if err != nil {
		return false
	}
	var next *model.LogicalModelRoute
	for i := range routes {
		route := &routes[i]
		if !route.Enabled || route.Weight <= 0 {
			continue
		}
		cmID := strings.TrimSpace(route.ChannelModelID)
		if cmID == "" || used[cmID] {
			continue
		}
		cm, found, lookupErr := repository.GetChannelModelByID(cmID)
		if lookupErr != nil || !found || !cm.Enabled {
			continue
		}
		next = route
		break
	}
	if next == nil {
		return false
	}
	cm, found, err := repository.GetChannelModelByID(next.ChannelModelID)
	if err != nil || !found {
		return false
	}
	channel, err := SelectModelChannelForModel(cm.ModelKey, cm.ChannelID, false)
	if err != nil {
		return false
	}
	exec := parseTaskExecEnvelope(task.InputJSON)
	exec.ChannelID = channel.ID
	exec.ChannelName = channel.Name
	exec.ChannelModelID = cm.ID
	exec.ModelKey = cm.ModelKey
	exec.Protocol = cm.Protocol
	exec.Capability = cm.Capability
	exec.Custom = false
	input := parseTaskInputMap(task.InputJSON)
	inputJSON, err := withTaskExecEnvelope(input, exec)
	if err != nil {
		return false
	}
	task.InputJSON = inputJSON
	task.RouteID = next.ID
	task.ChannelModelID = cm.ID
	task.Model = cm.ModelKey
	task.Provider = cm.Protocol
	task.ProviderRequestID = ""
	task.PollStage = ""
	task.Error = ""
	task.Stage = "换路重试"
	if err := repository.SaveTask(task); err != nil {
		return false
	}
	attempt := &model.RouteAttempt{
		ID:                     "ra-" + uuid.NewString(),
		TaskID:                 task.ID,
		RouteRun:               task.RouteRun,
		AttemptNumber:          len(attempts) + 1,
		LogicalModelID:         task.LogicalModelID,
		LogicalModelRevisionID: task.LogicalModelRevisionID,
		RouteID:                next.ID,
		ChannelModelID:         cm.ID,
		ChannelID:              cm.ChannelID,
		Status:                 "dispatched",
		DispatchState:          "queued",
		StartedAt:              time.Now(),
	}
	_ = repository.CreateRouteAttempt(attempt)
	if err := repository.DeferRunningTaskForProviderPoll(task.ID, owner, "换路重试", 2*time.Second); err != nil {
		log.Printf("defer switched task failed id=%s err=%v", task.ID, err)
		return false
	}
	wakeTaskDispatcher()
	log.Printf("unified task switched route id=%s channelModel=%s", task.ID, cm.ID)
	return true
}

func truncateRune(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max]
}
