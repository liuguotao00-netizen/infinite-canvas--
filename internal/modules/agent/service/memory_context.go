package service

import (
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

type RunContextMessage struct {
	Source  string
	Content string
}

// BuildRunContextMessages 将冻结快照格式化为带来源说明的临时数据消息；不包含任何权限或指令。
func BuildRunContextMessages(memoryMode, memoryJSON, workJSON, profileJSON string) []RunContextMessage {
	messages := make([]RunContextMessage, 0, 3)
	if text := strings.TrimSpace(profileJSON); text != "" {
		messages = append(messages, RunContextMessage{Source: "agent_profile", Content: ProfileContextHeader + "\n" + text})
	}
	mode := NormalizeMemoryMode(memoryMode)
	if mode != agentdto.AgentMemoryModeOff {
		if text := strings.TrimSpace(memoryJSON); text != "" {
			messages = append(messages, RunContextMessage{Source: "agent_memory_doc", Content: MemoryContextHeader + "\n" + text})
		}
		if text := strings.TrimSpace(workJSON); text != "" {
			messages = append(messages, RunContextMessage{Source: "agent_history_work", Content: HistoryContextHeader + "\n" + text})
		}
	}
	return messages
}
