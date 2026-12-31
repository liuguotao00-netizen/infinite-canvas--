package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (AgentRun) TableName() string                  { return "agent_runs" }
func (AgentRunEvent) TableName() string             { return "agent_run_events" }
func (AgentPiSession) TableName() string            { return "agent_pi_sessions" }
func (AgentToolCall) TableName() string             { return "agent_tool_calls" }
func (AgentMemoryDocument) TableName() string       { return "agent_memory_documents" }
func (AgentMemoryRevision) TableName() string       { return "agent_memory_revisions" }
func (AgentProfile) TableName() string              { return "agent_profiles" }
func (AgentCanvasMemorySettings) TableName() string { return "agent_canvas_memory_settings" }
func (AgentMemoryCandidate) TableName() string      { return "agent_memory_candidates" }
func (AgentRunContext) TableName() string           { return "agent_run_contexts" }
func (ConversationDeletion) TableName() string      { return "agent_conversation_deletions" }
