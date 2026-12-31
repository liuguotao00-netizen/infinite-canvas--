package model

// Models 返回 agent 模块全部持久化表模型（共 21 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&AgentRun{},
		&AgentRunEvent{},
		&AgentPiSession{},
		&AgentToolCall{},
		&AgentCanvasMutation{},
		&AgentMemoryDocument{},
		&AgentMemoryRevision{},
		&AgentProfile{},
		&AgentCanvasMemorySettings{},
		&AgentMemoryCandidate{},
		&AgentRunContext{},
		&ConversationDeletion{},
		&ActionIntent{},
		&SessionPermission{},
		&ConversationWork{},
		&Approval{},
		&ExecutionAttempt{},
		&WaitingCall{},
		&MediaBatch{},
		&ProjectCheckpoint{},
		&TurnBudget{},
	}
}
