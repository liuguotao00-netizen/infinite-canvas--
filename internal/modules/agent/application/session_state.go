package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// restoreConversationAgentState 从同会话上一轮状态、工作记录与当前画布事实恢复 phase/摘要/计划/引用。
// 只接受白名单事实字段并过滤已不存在的节点；跨轮从不复制任何审批或授权记录。
func (s *Service) restoreConversationAgentState(ctx context.Context, userID, projectID, conversationID string, project agentdto.CanvasProjectSnapshot) (map[string]any, error) {
	restored := initialAgentState()
	if strings.TrimSpace(conversationID) == "" {
		return restored, nil
	}
	var previous map[string]any
	previousFinalText := ""
	if runs, err := s.store.ListRunsByConversation(ctx, userID, projectID, conversationID, 1); err != nil {
		return nil, err
	} else if len(runs) > 0 {
		if state, parseErr := parseRunState(runs[0].StateJSON); parseErr != nil {
			s.logger.Warn("previous agent run state_json corrupted during conversation restore", "run_id", runs[0].ID, "err", parseErr)
		} else if state != nil {
			previous = state.AgentState
			previousFinalText = strings.TrimSpace(state.FinalText)
		}
	}
	var work agentdto.WorkSnapshot
	work, err := s.store.ReadWork(ctx, userID, projectID, conversationID)
	if err != nil {
		return nil, err
	}
	if work.Version > 0 || len(work.Steps) > 0 {
		cards, readErr := s.store.WorkReceipts(ctx, userID, projectID, conversationID, work.Since)
		if readErr != nil {
			return nil, readErr
		}
		agentservice.ProjectWork(&work, cards, time.Now().UTC())
	}

	existing := make(map[string]map[string]any, len(project.Nodes))
	pendingTasks := []any{}
	completedTasks := []any{}
	for _, node := range project.Nodes {
		id := stringValue(node["id"])
		if id == "" {
			continue
		}
		existing[id] = node
		meta := mapFieldAny(node, "metadata")
		taskID := stringValue(meta["taskId"])
		if taskID == "" {
			continue
		}
		switch stringValue(meta["status"]) {
		case "loading", "pending", "running", "queued":
			pendingTasks = appendUniqueAny(pendingTasks, taskID)
		case "success", "completed":
			completedTasks = appendUniqueAny(completedTasks, taskID)
		}
	}

	approvedIDs := filterExistingNodeIDs(previousStringList(previous["approvedNodeIds"]), existing, 50)
	referenceIDs := filterExistingNodeIDs(previousStringList(previous["referenceNodeIds"]), existing, 50)
	for _, step := range work.Steps {
		for _, input := range step.Inputs {
			if _, ok := existing[input]; ok {
				referenceIDs = appendUniqueStringIDs(referenceIDs, input, 50)
			}
		}
		if step.State == "completed" {
			for _, id := range []string{step.Product, step.Node} {
				if _, ok := existing[id]; ok {
					approvedIDs = appendUniqueStringIDs(approvedIDs, id, 50)
				}
			}
		}
	}

	phase := validAgentPhase(stringValue(previous["phase"]))
	if phase == "" {
		phase = deriveAgentPhase(work, project)
	}
	brief := stringValue(previous["brief"])
	if brief == "" && previousFinalText != "" {
		brief = kernel.TruncateRunes(previousFinalText, 300)
	}
	if brief == "" {
		brief = deriveCanvasBrief(work, project)
	}
	plan := stringValue(previous["approvedPlan"])
	if plan == "" {
		plan = derivePlanFromWork(work)
	}

	restored["phase"] = phase
	if brief != "" {
		restored["brief"] = brief
	}
	if plan != "" {
		restored["approvedPlan"] = plan
	}
	if duration, ok := numberFromAny(previous["targetDurationSeconds"]); ok && duration > 0 {
		restored["targetDurationSeconds"] = duration
	}
	restored["approvedNodeIds"] = approvedIDs
	restored["referenceNodeIds"] = referenceIDs
	if len(pendingTasks) > 0 {
		restored["pendingTaskIds"] = pendingTasks
	}
	if len(completedTasks) > 0 {
		restored["completedTaskIds"] = completedTasks
	}
	return restored, nil
}

func validAgentPhase(phase string) string {
	switch phase {
	case "intake", "concept", "script", "breakdown", "references", "storyboard", "video", "audio", "review", "complete":
		return phase
	default:
		return ""
	}
}

// deriveAgentPhase 从工作步骤与当前画布事实确定可解释的阶段；无法判断时保持 intake。
func deriveAgentPhase(work agentdto.WorkSnapshot, project agentdto.CanvasProjectSnapshot) string {
	if len(work.Steps) > 0 {
		for _, step := range work.Steps {
			if step.State == "completed" {
				continue
			}
			if step.Stage == "media" {
				switch step.Tool {
				case "generate_video", "analyze_video":
					return "video"
				case "generate_audio":
					return "audio"
				case "generate_image", "edit_image":
					return "storyboard"
				}
			}
			if step.Stage == "canvas" {
				switch step.Tool {
				case "create_primary_script_node", "create_text_node", "update_text_node":
					return "script"
				}
			}
			if fromCanvas := derivePhaseFromCanvas(project); fromCanvas != "intake" {
				return fromCanvas
			}
			return "script"
		}
		return "review"
	}
	return derivePhaseFromCanvas(project)
}

func derivePhaseFromCanvas(project agentdto.CanvasProjectSnapshot) string {
	pending := ""
	hasVideo, hasAudio, hasImage, hasText := false, false, false, false
	for _, node := range project.Nodes {
		nodeType := stringValue(node["type"])
		meta := mapFieldAny(node, "metadata")
		switch stringValue(meta["status"]) {
		case "loading", "pending", "running", "queued":
			switch nodeType {
			case "video":
				pending = "video"
			case "audio":
				if pending == "" {
					pending = "audio"
				}
			case "image", "panorama":
				if pending == "" {
					pending = "storyboard"
				}
			}
		}
		switch nodeType {
		case "video":
			hasVideo = true
		case "audio":
			hasAudio = true
		case "image", "panorama":
			hasImage = true
		case "text":
			hasText = true
		}
	}
	switch {
	case pending != "":
		return pending
	case hasVideo:
		return "video"
	case hasAudio:
		return "audio"
	case hasImage:
		return "storyboard"
	case hasText:
		return "script"
	default:
		return "intake"
	}
}

func deriveCanvasBrief(work agentdto.WorkSnapshot, project agentdto.CanvasProjectSnapshot) string {
	summary := fmt.Sprintf("画布《%s》当前共 %d 个节点、%d 条连线", project.Title, len(project.Nodes), len(project.Connections))
	if len(work.Steps) > 0 {
		summary += fmt.Sprintf("，计划 %d 步", len(work.Steps))
	}
	return summary
}

func derivePlanFromWork(work agentdto.WorkSnapshot) string {
	if len(work.Steps) == 0 {
		return ""
	}
	lines := make([]string, 0, len(work.Steps))
	for index, step := range work.Steps {
		state := step.State
		if state == "" {
			state = "ready"
		}
		line := fmt.Sprintf("%d. [%s] %s", index+1, state, step.Title)
		if step.Tool != "" && step.Stage != "advice" {
			line += "（" + step.Tool + "）"
		}
		lines = append(lines, line)
	}
	return kernel.TruncateRunes(strings.Join(lines, "\n"), 2000)
}

func previousStringList(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				out = append(out, strings.TrimSpace(text))
			}
		}
		return out
	default:
		return nil
	}
}

func filterExistingNodeIDs(ids []string, existing map[string]map[string]any, limit int) []any {
	out := make([]any, 0, min(len(ids), limit))
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || len(out) >= limit {
			continue
		}
		if _, ok := existing[id]; !ok {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func appendUniqueStringIDs(list []any, value string, limit int) []any {
	if value == "" || len(list) >= limit {
		return list
	}
	for _, item := range list {
		if existing, ok := item.(string); ok && existing == value {
			return list
		}
	}
	return append(list, value)
}

func appendUniqueAny(list []any, value string) []any {
	for _, item := range list {
		if existing, ok := item.(string); ok && existing == value {
			return list
		}
	}
	return append(list, value)
}

func numberFromAny(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}
