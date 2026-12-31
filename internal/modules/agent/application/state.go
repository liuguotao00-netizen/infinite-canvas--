package application

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/application/mediainspect"
	"mfncanvas/internal/modules/agent/application/prompting"
	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
)

type providerContinuityRecord struct {
	Step              int               `json:"step,omitempty"`
	ToolCallIDs       []string          `json:"toolCallIds,omitempty"`
	Text              string            `json:"text,omitempty"`
	ResponseItems     []map[string]any  `json:"responseItems,omitempty"`
	ThoughtSignatures map[string]string `json:"thoughtSignatures,omitempty"`
}

type deliveredImageBatch = mediainspect.DeliveredBatch
type promptSectionSpan = prompting.PromptSectionSpan
type promptSection = prompting.PromptSection
type messageSource = prompting.MessageSource

// runState 是持久化在 agent_runs.state_json 的可恢复运行状态（非模型上下文权威）。
type runState struct {
	Prompt                string                         `json:"prompt,omitempty"`
	References            []agentdto.Reference           `json:"references,omitempty"`
	SelectedNodeIDs       []string                       `json:"selectedNodeIds,omitempty"`
	SkillPool             []agentdto.SkillCatalogEntry   `json:"skillPool,omitempty"`
	PinnedSkillIDs        []string                       `json:"pinnedSkillIds,omitempty"`
	MentionedSkillIDs     []string                       `json:"mentionedSkillIds,omitempty"`
	SkillHints            string                         `json:"skillHints,omitempty"`
	Knowledge             prompting.FrozenKnowledgeState `json:"knowledge,omitempty"`
	AgentState            map[string]any                 `json:"agentState,omitempty"`
	EnableVideoAnalysis   bool                           `json:"enableVideoAnalysis,omitempty"`
	LocalBridgeAvailable  bool                           `json:"localBridgeAvailable,omitempty"`
	MemoryMode            string                         `json:"memoryMode,omitempty"`
	CandidateCardsEnabled *bool                          `json:"candidateCardsEnabled,omitempty"`
	Step                  int                            `json:"step,omitempty"`
	InFlightStep          int                            `json:"inFlightStep,omitempty"`
	Attempt               int                            `json:"attempt,omitempty"`
	TriedRouteIDs         []string                       `json:"triedRouteIds,omitempty"`
	RouteID               string                         `json:"routeId,omitempty"`
	ThinkingLevel         string                         `json:"thinkingLevel,omitempty"`
	UserThinkingLevel     string                         `json:"userThinkingLevel,omitempty"`
	Model                 agentdto.ResolvedModelInfo     `json:"model,omitempty"`
	// 与任务游标同事务保存是否越过单字符分隔符，恢复时仍屏蔽后续 JSON。
	TextFence                bool                               `json:"textFence,omitempty"`
	ReasoningFence           bool                               `json:"reasoningFence,omitempty"`
	Suggestions              []string                           `json:"suggestions,omitempty"`
	FinalText                string                             `json:"finalText,omitempty"`
	ActiveMessageID          string                             `json:"activeMessageId,omitempty"`
	ActiveMessageStarted     bool                               `json:"activeMessageStarted,omitempty"`
	PendingPiMessageEndID    string                             `json:"pendingPiMessageEndId,omitempty"`
	ActiveTaskIDs            []string                           `json:"activeTaskIds,omitempty"`
	HideReadToolsForNextStep bool                               `json:"hideReadToolsForNextStep,omitempty"`
	ProviderContinuity       []providerContinuityRecord         `json:"providerContinuity,omitempty"`
	GeneratedMediaTasks      int                                `json:"generatedMediaTasks,omitempty"`
	GeneratedVideoSecs       int                                `json:"generatedVideoSeconds,omitempty"`
	SessionRevision          int64                              `json:"sessionRevision,omitempty"`
	LastErrorCode            string                             `json:"lastErrorCode,omitempty"`
	LastErrorMessage         string                             `json:"lastErrorMessage,omitempty"`
	WaitingCallID            string                             `json:"waitingCallId,omitempty"`
	WaitingCallIDs           []string                           `json:"waitingCallIds,omitempty"`
	ToolCorrections          map[string]agentdto.ToolCorrection `json:"toolCorrections,omitempty"`
	// 连续含参数问题模型步计数：同批多个错误只计一次，重放不计数，仅在写工具成功或曾错工具恢复后重置；
	// TotalCorrectionSteps 跨整轮累计（绝不因穿插只读查询重置），防止换工具轮流报错无限绕过。
	InvalidArgumentSteps        int                                `json:"invalidArgumentSteps,omitempty"`
	TotalCorrectionSteps        int                                `json:"totalCorrectionSteps,omitempty"`
	InvalidArgumentStep         int                                `json:"invalidArgumentStep,omitempty"`
	InvalidArgumentRecorded     bool                               `json:"invalidArgumentRecorded,omitempty"`
	StepHadInvalidArguments     bool                               `json:"stepHadInvalidArguments,omitempty"`
	StepHadEffectiveProgress    bool                               `json:"stepHadEffectiveProgress,omitempty"`
	ToolCorrectionExhausted     bool                               `json:"toolCorrectionExhausted,omitempty"`
	ExposedToolNames            []string                           `json:"exposedToolNames,omitempty"`
	PendingConsumeWaitingCallID string                             `json:"pendingConsumeWaitingCallId,omitempty"`
	CompletedBatchActions       []agentdto.DeferredCompletedAction `json:"completedBatchActions,omitempty"`
	// 预算/任务数/视频秒数耗尽后的稳定停止码；存在时后续模型步直接停止，不继续收费建单。
	BudgetStoppedCode    string `json:"budgetStoppedCode,omitempty"`
	BudgetStoppedMessage string `json:"budgetStoppedMessage,omitempty"`
	// 内部来源边界只保存分类与字节长度，不复制提示原文，不进入模型请求/Pi 快照/统计日志。
	SystemPromptSections []promptSectionSpan `json:"systemPromptSections,omitempty"`
	UserPromptSections   []promptSectionSpan `json:"userPromptSections,omitempty"`
	// KindPrepare 视觉看图状态：只保存账号 resource: 引用与回执元数据，绝不存 base64 像素数据。
	PendingImageInspections []agentdto.StagedImageInspection `json:"pendingImageInspections,omitempty"`
	DeliveredImageBatches   []deliveredImageBatch            `json:"deliveredImageBatches,omitempty"`
	ImageInspectCalls       int                              `json:"imageInspectCalls,omitempty"`
	ImageInspectCounts      map[string]int                   `json:"imageInspectCounts,omitempty"`
	UpdatedAt               time.Time                        `json:"updatedAt,omitempty"`
}

// parseRunState 反序列化持久化的 runState；损坏 JSON 必须显式报错（fail-closed），
// 禁止静默归零预算、步数或纠偏护栏。
func parseRunState(raw string) (*runState, error) {
	state := &runState{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		state.AgentState = map[string]any{}
		return state, nil
	}
	if err := json.Unmarshal([]byte(raw), state); err != nil {
		return nil, fmt.Errorf("agent run state_json corrupted: %w", err)
	}
	if state.AgentState == nil {
		state.AgentState = map[string]any{}
	}
	return state, nil
}

func encodeRunState(state *runState) string {
	if state == nil {
		return "{}"
	}
	state.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(state)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func decodeModelSelection(raw string) agentdto.ModelSelection {
	var selection agentdto.ModelSelection
	_ = json.Unmarshal([]byte(strings.TrimSpace(raw)), &selection)
	return selection
}

func encodeModelSelection(selection agentdto.ModelSelection) string {
	raw, err := json.Marshal(selection)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func runSnapshot(run *agentdto.AgentRun, latestSeq int64) agentdto.RunSnapshot {
	if run == nil {
		return agentdto.RunSnapshot{}
	}
	snapshot := agentdto.RunSnapshot{
		ID: run.ID, ProjectID: run.ProjectID, ConversationID: run.ConversationID,
		Status: run.Status, Revision: run.Revision, LatestEventSeq: latestSeq,
		ModelSelection: decodeModelSelection(run.ModelSelectionJSON), ThinkingLevel: run.ThinkingLevel,
		AgentTurnID: run.AgentTurnID, MaxCredits: run.MaxCredits, MaxSteps: run.MaxSteps,
		MaxGenerationTasks: run.MaxGenerationTasks, MaxVideoSeconds: run.MaxVideoSeconds,
		BudgetExpiresAt: run.BudgetExpiresAt,
		ActiveTaskID:    run.ActiveTaskID, ErrorCode: run.ErrorCode, Error: run.Error,
		CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt, CompletedAt: run.CompletedAt,
	}
	if run.Status == agentdto.RunStatusCompleted {
		if state, err := parseRunState(run.StateJSON); err == nil && state != nil {
			snapshot.FinalText, snapshot.Suggestions = state.FinalText, state.Suggestions
		}
	}
	return snapshot
}

func initialAgentState() map[string]any {
	return map[string]any{
		"phase":            "intake",
		"approvedNodeIds":  []any{},
		"referenceNodeIds": []any{},
		"pendingTaskIds":   []any{},
		"completedTaskIds": []any{},
	}
}

// appendActiveTaskID 原子向 runState.ActiveTaskIDs 追加在途媒体任务 ID，并返回向下投影到 agent_runs.active_task_id 的末项。
func appendActiveTaskID(state *runState, taskID string) string {
	taskID = strings.TrimSpace(taskID)
	if state == nil || taskID == "" {
		return lastActiveTaskID(state)
	}
	for _, existing := range state.ActiveTaskIDs {
		if existing == taskID {
			return lastActiveTaskID(state)
		}
	}
	state.ActiveTaskIDs = append(state.ActiveTaskIDs, taskID)
	return taskID
}

// removeActiveTaskIDs 原子从 runState.ActiveTaskIDs 移除已完成/中止的任务 ID，并返回剩余末项供 active_task_id 向下投影。
func removeActiveTaskIDs(state *runState, removeIDs []string) string {
	if state == nil || len(state.ActiveTaskIDs) == 0 {
		return ""
	}
	if len(removeIDs) == 0 {
		return lastActiveTaskID(state)
	}
	drop := make(map[string]struct{}, len(removeIDs))
	for _, id := range removeIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			drop[trimmed] = struct{}{}
		}
	}
	next := state.ActiveTaskIDs[:0]
	for _, existing := range state.ActiveTaskIDs {
		if _, found := drop[existing]; !found {
			next = append(next, existing)
		}
	}
	if len(next) == 0 {
		state.ActiveTaskIDs = nil
		return ""
	}
	state.ActiveTaskIDs = next
	return next[len(next)-1]
}

func lastActiveTaskID(state *runState) string {
	if state == nil || len(state.ActiveTaskIDs) == 0 {
		return ""
	}
	return state.ActiveTaskIDs[len(state.ActiveTaskIDs)-1]
}

// collectActiveTaskIDs 合并 state.ActiveTaskIDs 与标量列 active_task_id（去重），确保取消/失败/过期时不遗漏任何在途任务。
func collectActiveTaskIDs(state *runState, scalar string) []string {
	seen := map[string]struct{}{}
	var out []string
	if state != nil {
		for _, id := range state.ActiveTaskIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
	}
	if id := strings.TrimSpace(scalar); id != "" {
		if _, ok := seen[id]; !ok {
			out = append(out, id)
		}
	}
	return out
}

func mapFieldAny(object map[string]any, key string) map[string]any {
	if object == nil {
		return map[string]any{}
	}
	if value, ok := object[key].(map[string]any); ok && value != nil {
		return value
	}
	return map[string]any{}
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func parsePiAssistantContent(raw json.RawMessage) (string, string, []map[string]any) {
	if len(raw) == 0 {
		return "", "", nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, "", nil
	}
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw), "", nil
	}
	var textBuilder, thinkingBuilder strings.Builder
	toolCalls := []map[string]any{}
	for _, part := range parts {
		switch stringValue(part["type"]) {
		case "text":
			textBuilder.WriteString(stringValue(part["text"]))
		case "thinking":
			thinkingBuilder.WriteString(stringValue(part["thinking"]))
		case "toolCall":
			args := part["arguments"]
			if args == nil {
				args = map[string]any{}
			}
			item := map[string]any{
				"id": stringValue(part["id"]), "name": stringValue(part["name"]), "arguments": args,
			}
			if signature := stringValue(part["thoughtSignature"]); strings.TrimSpace(signature) != "" {
				item["thoughtSignature"] = signature
			}
			toolCalls = append(toolCalls, item)
		}
	}
	return textBuilder.String(), thinkingBuilder.String(), toolCalls
}

func openAIToolsFromSpecs(specs []tools.ToolSpec) []map[string]any {
	result := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		result = append(result, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name": spec.Name, "description": spec.Description, "parameters": spec.Parameters,
			},
		})
	}
	return result
}
