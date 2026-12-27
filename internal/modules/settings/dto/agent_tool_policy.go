package dto

// AgentToolPolicy 是平台级 Agent 服务端工具开关配置，存 settings key=agent_tool_policy。
type AgentToolPolicy struct {
	Revision      int64    `json:"revision"`
	DisabledTools []string `json:"disabledTools"`
}
