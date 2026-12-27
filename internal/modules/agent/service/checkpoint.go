package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// ProjectCheckpointInput 是确定性检查点归约所需的权威事实投影。
type ProjectCheckpointInput struct {
	CanvasRevision int64
	Nodes          []map[string]any
	Connections    []map[string]any
	Cards          []dto.ActionCard
	Work           dto.WorkSnapshot
	Waiting        []agentmodel.WaitingCall
}

// BuildProjectCheckpoint 只使用权威版本、审批回执、计划进度和等待调用生成确定性检查点。
// 同一输入必得同一 Hash；不依赖当前时间、随机数、模型输出或旧摘要，不作为授权凭据。
func BuildProjectCheckpoint(in ProjectCheckpointInput) dto.ProjectCheckpointView {
	view := dto.ProjectCheckpointView{CanvasRevision: in.CanvasRevision}
	seenNode := map[string]bool{}
	for _, node := range in.Nodes {
		id := checkpointString(node["id"])
		if id == "" || seenNode[id] {
			continue
		}
		seenNode[id] = true
		meta, _ := node["metadata"].(map[string]any)
		raw, _ := json.Marshal(node)
		sum := sha256.Sum256(raw)
		view.Objects = append(view.Objects, dto.CheckpointObject{
			ID: id, Type: checkpointString(node["type"]), Status: checkpointString(meta["status"]),
			TaskID: checkpointString(meta["taskId"]), Version: hex.EncodeToString(sum[:])[:12],
		})
	}
	sort.Slice(view.Objects, func(i, j int) bool { return view.Objects[i].ID < view.Objects[j].ID })

	cards := append([]dto.ActionCard(nil), in.Cards...)
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].Intent.CreatedAt.Equal(cards[j].Intent.CreatedAt) {
			return cards[i].Intent.ID < cards[j].Intent.ID
		}
		return cards[i].Intent.CreatedAt.Before(cards[j].Intent.CreatedAt)
	})
	nodeTask := map[string]string{}
	for _, node := range in.Nodes {
		meta, _ := node["metadata"].(map[string]any)
		nodeTask[checkpointString(node["id"])] = checkpointString(meta["taskId"])
	}
	nodeExists := func(id string) bool {
		_, ok := nodeTask[id]
		return ok
	}
	taskSet := map[string]dto.CheckpointTask{}
	for _, c := range cards {
		i := c.Intent
		var cmd frozenCheckpointCommand
		if json.Unmarshal([]byte(i.Command), &cmd) == nil {
			node := checkpointString(cmd.Result["nodeId"])
			if i.Stage == "media" {
				node = cmd.Request.NodeID
			}
			var receipt struct {
				TaskID string `json:"taskId"`
			}
			_ = json.Unmarshal([]byte(c.Attempt.Receipt), &receipt)
			task := receipt.TaskID
			if task == "" {
				task = nodeTask[node]
			}
			current := node != "" && nodeExists(node) && (task == "" || nodeTask[node] == task)
			if len(view.Decisions) < 64 || c.Approval.State == "pending" || c.Attempt.State == "claimed" || c.Attempt.State == "unconfirmed" {
				view.Decisions = append(view.Decisions, dto.CheckpointDecision{
					IntentID: i.ID, ApprovalID: c.Approval.ID, Tool: i.Tool, Stage: i.Stage, Decision: c.Approval.State,
					State: c.Attempt.State, Revision: i.Revision, Node: node, TaskID: task, Current: current, ActionKey: i.ActionKey,
				})
			}
			if c.Approval.DecidedAt != nil {
				view.Confirmed = append(view.Confirmed, dto.CheckpointConfirmation{
					IntentID: i.ID, ApprovalID: c.Approval.ID, Actor: c.Approval.Actor, Decision: c.Approval.State,
					Reason: c.Approval.Reason, DecidedAt: c.Approval.DecidedAt.UTC().Format("2006-01-02T15:04:05Z"),
				})
			}
			if task != "" {
				taskSet[task] = dto.CheckpointTask{TaskID: task, IntentID: i.ID, Node: node, State: c.Attempt.State, Decision: c.Approval.State, Stage: i.Stage, Current: current}
			}
		}
	}
	if len(view.Confirmed) > 32 {
		view.Confirmed = view.Confirmed[len(view.Confirmed)-32:]
	}
	for _, item := range taskSet {
		view.TaskIDs = append(view.TaskIDs, item)
	}
	sort.Slice(view.TaskIDs, func(i, j int) bool { return view.TaskIDs[i].TaskID < view.TaskIDs[j].TaskID })

	for _, step := range in.Work.Steps {
		if step.State == "completed" || step.State == "" {
			continue
		}
		view.PendingTodos = append(view.PendingTodos, dto.CheckpointTodo{
			ID: step.ID, Title: step.Title, State: step.State, Tool: step.Tool, Stage: step.Stage,
			Depends: append([]string(nil), step.Depends...), Node: step.Node, IntentID: step.Intent,
			Product: step.Product, TaskID: step.Task, StepVersion: step.StepVersion,
		})
	}
	sort.Slice(view.PendingTodos, func(i, j int) bool { return view.PendingTodos[i].ID < view.PendingTodos[j].ID })

	if f := in.Work.Form; f != nil && f.State == "waiting_input" {
		fields := make([]string, 0, len(f.Fields))
		for _, field := range f.Fields {
			fields = append(fields, field.ID+":"+field.Kind)
		}
		view.UnansweredForms = append(view.UnansweredForms, dto.CheckpointForm{
			ID: f.ID, Version: f.Version, State: f.State, Fields: fields, Expires: f.Expires.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	waiting := append([]agentmodel.WaitingCall(nil), in.Waiting...)
	sort.SliceStable(waiting, func(i, j int) bool {
		if waiting[i].CreatedAt.Equal(waiting[j].CreatedAt) {
			return waiting[i].ID < waiting[j].ID
		}
		return waiting[i].CreatedAt.Before(waiting[j].CreatedAt)
	})
	for _, w := range waiting {
		if w.Status == dto.WaitingCallStatusResumed || w.Status == dto.WaitingCallStatusCancelled || w.Status == dto.WaitingCallStatusExpired {
			continue
		}
		view.WaitingCalls = append(view.WaitingCalls, dto.CheckpointWaitingCall{
			ID: w.ID, Runtime: w.Runtime, CallID: w.CallID, FormID: w.FormID, FormVersion: w.FormVersion, Status: w.Status,
		})
	}
	if len(view.WaitingCalls) > 8 {
		view.WaitingCalls = view.WaitingCalls[len(view.WaitingCalls)-8:]
	}
	view.Hash = checkpointHash(view)
	return view
}

type frozenCheckpointCommand struct {
	Result  map[string]any `json:"result"`
	Request struct {
		NodeID string `json:"NodeID"`
	} `json:"request"`
}

func checkpointHash(view dto.ProjectCheckpointView) string {
	copyView := view
	copyView.Version = 0
	copyView.Hash = ""
	raw, _ := json.Marshal(copyView)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// CheckpointContextText 把确定性检查点序列化为受上限约束的恢复上下文；摘要不代表批准。
func CheckpointContextText(view dto.ProjectCheckpointView, limit int) string {
	if limit <= 0 {
		limit = 6000
	}
	trimmed := view
	if len(trimmed.Decisions) > 12 {
		trimmed.Decisions = trimmed.Decisions[len(trimmed.Decisions)-12:]
	}
	if len(trimmed.Objects) > 60 {
		trimmed.Objects = trimmed.Objects[:60]
	}
	if len(trimmed.TaskIDs) > 20 {
		trimmed.TaskIDs = trimmed.TaskIDs[len(trimmed.TaskIDs)-20:]
	}
	raw, _ := json.Marshal(trimmed)
	text := string(raw)
	if len(text) > limit {
		text = strings.TrimSpace(TruncateUTF8(text, limit))
	}
	return text
}

// AnswersEqual 规范化比较表单答案，用于同答重复提交的幂等重放。
func AnswersEqual(a, b map[string]json.RawMessage) bool {
	normalize := func(in map[string]json.RawMessage) string {
		keys := make([]string, 0, len(in))
		parsed := map[string]any{}
		for k, raw := range in {
			keys = append(keys, k)
			var v any
			_ = json.Unmarshal(raw, &v)
			parsed[k] = v
		}
		sort.Strings(keys)
		out := make([]map[string]any, 0, len(keys))
		for _, k := range keys {
			out = append(out, map[string]any{"k": k, "v": parsed[k]})
		}
		raw, _ := json.Marshal(out)
		return string(raw)
	}
	return normalize(a) == normalize(b)
}

func checkpointString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
