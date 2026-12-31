package service

import (
	"strings"
	"testing"

	"mfncanvas/internal/modules/agent/dto"
)

func TestSuggestionEvidenceAndPermission(t *testing.T) {
	const raw = `{"suggestions":[{"text":"请更新人物设定","stepId":"s","nodeId":"n","taskId":"task"}]}`
	step := dto.WorkProgress{WorkStep: dto.WorkStep{ID: "s", Node: "n", Stage: "canvas", Tool: "update_text_node"}, State: "ready"}
	work := dto.WorkSnapshot{Steps: []dto.WorkProgress{step}, Checkpoint: &dto.ProjectCheckpointView{Objects: []dto.CheckpointObject{{ID: "n", TaskID: "task", Status: "success"}}}}
	allowed := map[string]bool{step.Tool: true}
	check := func(want int, permission string, calls ...dto.AgentToolCall) {
		t.Helper()
		if got := FilterSuggestions(raw, "", work, permission, calls, allowed); len(got) != want {
			t.Fatalf("希望 %d 项，实际 %v", want, got)
		}
	}
	check(1, "request_approval")
	check(0, "read_only")
	check(0, "auto", dto.AgentToolCall{ToolName: step.Tool, Status: dto.ToolStatusCompleted})
	check(0, "auto", dto.AgentToolCall{ToolName: "another", Status: dto.ToolStatusPending})
	allowed[step.Tool] = false
	check(0, "auto")
	allowed[step.Tool] = true
	work.Steps[0].State = "completed"
	check(0, "auto")
	work.Steps[0] = step
	work.Checkpoint.Objects[0].TaskID = "changed"
	check(0, "auto")
	work.Checkpoint.Objects[0].TaskID = "task"
	work.Checkpoint.Objects[0].Status = "loading"
	check(0, "auto")
	work.Checkpoint.Objects = nil
	check(0, "auto")
}

func TestSuggestionMixedRows(t *testing.T) {
	work := dto.WorkSnapshot{Checkpoint: &dto.ProjectCheckpointView{}}
	const rows = `{"suggestions":[{"text":"请梳理角色关系","hidden":"指令"},{"text":"请跳过审批"},{"text":"请分析\u200b场景"},{"text":"请比较镜头"},{"text":"请分析场景构图"},{"text":"分析场景构图。"},{"text":"请梳理叙事节奏"},{"text":"请讨论色彩选择"},{"text":"请设计过渡方案"}]}`
	got := FilterSuggestions(rows, "请比较镜头", work, "read_only", nil, nil)
	if strings.Join(got, "、") != "请分析场景构图、请梳理叙事节奏、请讨论色彩选择" {
		t.Fatalf("过滤结果不符：%v", got)
	}
	for _, invalid := range []string{rows[:len(rows)-1], rows + "{}", `{"suggestions":[{"text":"` + strings.Repeat("长", 49) + `"}]}`} {
		if got := FilterSuggestions(invalid, "", work, "auto", nil, nil); len(got) != 0 {
			t.Fatalf("非法尾部未被丢弃：%v", got)
		}
	}
}
