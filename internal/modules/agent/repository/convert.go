package repository

import (
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func runsToDTO(rows []agentmodel.AgentRun) []agentdto.AgentRun {
	if rows == nil {
		return nil
	}
	out := make([]agentdto.AgentRun, len(rows))
	for i := range rows {
		out[i] = agentdto.AgentRun(rows[i])
	}
	return out
}

func runEventsToDTO(rows []agentmodel.AgentRunEvent) []agentdto.AgentRunEvent {
	if rows == nil {
		return nil
	}
	out := make([]agentdto.AgentRunEvent, len(rows))
	for i := range rows {
		out[i] = agentdto.AgentRunEvent(rows[i])
	}
	return out
}

func toolCallsToDTO(rows []agentmodel.AgentToolCall) []agentdto.AgentToolCall {
	if rows == nil {
		return nil
	}
	out := make([]agentdto.AgentToolCall, len(rows))
	for i := range rows {
		out[i] = agentdto.AgentToolCall(rows[i])
	}
	return out
}
