package service

import (
	"encoding/json"
	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
	"slices"
	"sort"
	"strings"
	"time"
)

// ConfirmationFingerprint 为结构化确认点生成稳定指纹；字段与选项顺序不影响语义，标签、类型与范围参与计算。
func ConfirmationFingerprint(fields []dto.WorkField) string {
	normalized := make([]map[string]any, 0, len(fields))
	for _, field := range fields {
		item := map[string]any{"id": field.ID, "label": strings.TrimSpace(field.Label), "kind": field.Kind}
		if len(field.Options) > 0 {
			options := append([]string(nil), field.Options...)
			sort.Strings(options)
			item["options"] = options
		}
		if field.Min != nil {
			item["min"] = *field.Min
		}
		if field.Max != nil {
			item["max"] = *field.Max
		}
		normalized = append(normalized, item)
	}
	sort.Slice(normalized, func(i, j int) bool {
		left, _ := normalized[i]["id"].(string)
		right, _ := normalized[j]["id"].(string)
		return left < right
	})
	return fingerprint(normalized)
}

// MergeAgentState 校验并合并会话级 Agent 状态补丁（phase/brief/targetDurationSeconds/approvedPlan/approvedNodeIds/referenceNodeIds）。
// 节点引用必须属于当前画布真实节点；版本 CAS 由调用方在同一事务内完成。
func MergeAgentState(current, patch map[string]any, nodes []map[string]any) (map[string]any, error) {
	if patch == nil {
		return current, nil
	}
	allowed := map[string]bool{
		"phase": true, "brief": true, "targetDurationSeconds": true, "approvedPlan": true,
		"approvedNodeIds": true, "referenceNodeIds": true,
	}
	next := map[string]any{}
	for key, value := range current {
		next[key] = value
	}
	for key := range patch {
		if !allowed[key] {
			return nil, kernel.BadRequest("会话状态包含不支持的字段：" + key)
		}
	}
	if value, exists := patch["phase"]; exists {
		phase, ok := value.(string)
		if !ok || !validAgentStatePhase(strings.TrimSpace(phase)) {
			return nil, kernel.BadRequest("phase 无效")
		}
		next["phase"] = strings.TrimSpace(phase)
	}
	for _, key := range []string{"brief", "approvedPlan"} {
		if value, exists := patch[key]; exists {
			text, ok := value.(string)
			if !ok {
				return nil, kernel.BadRequest(key + " 必须是字符串")
			}
			if len([]rune(text)) > 20000 {
				return nil, kernel.BadRequest(key + " 过长")
			}
			next[key] = strings.TrimSpace(text)
		}
	}
	if value, exists := patch["targetDurationSeconds"]; exists {
		number, ok := agentStateNumber(value)
		if !ok || number <= 0 || number > 86400 {
			return nil, kernel.BadRequest("targetDurationSeconds 必须是正数")
		}
		next["targetDurationSeconds"] = number
	}
	knownNodes := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		if id, _ := node["id"].(string); strings.TrimSpace(id) != "" {
			knownNodes[strings.TrimSpace(id)] = true
		}
	}
	for _, key := range []string{"approvedNodeIds", "referenceNodeIds"} {
		if value, exists := patch[key]; exists {
			ids, err := validateAgentStateNodeIDs(value, knownNodes, key)
			if err != nil {
				return nil, err
			}
			next[key] = ids
		}
	}
	return next, nil
}

func validAgentStatePhase(phase string) bool {
	switch phase {
	case "intake", "concept", "script", "breakdown", "references", "storyboard", "video", "audio", "review", "complete":
		return true
	default:
		return false
	}
}

func agentStateNumber(value any) (float64, bool) {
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

func validateAgentStateNodeIDs(value any, known map[string]bool, field string) ([]string, error) {
	var raw []any
	switch typed := value.(type) {
	case []any:
		raw = typed
	case []string:
		raw = make([]any, len(typed))
		for index, item := range typed {
			raw[index] = item
		}
	default:
		return nil, kernel.BadRequest(field + " 必须是节点 ID 数组")
	}
	if len(raw) > 50 {
		return nil, kernel.BadRequest(field + " 最多 50 个节点")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		id, ok := item.(string)
		id = strings.TrimSpace(id)
		if !ok || id == "" {
			return nil, kernel.BadRequest(field + " 包含无效节点 ID")
		}
		if !known[id] {
			return nil, kernel.BadRequest(field + " 引用了当前画布不存在的节点：" + id)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

// ValidateWork 要求按拓扑顺序声明依赖，拒绝循环、前向引用、重复步骤和不合法的阶段工具组合。
// 纯建议步骤不需要写工具，也不能引用不存在的目标；其完成只认可用户确认证据。
func ValidateWork(req dto.WorkRequest, nodes []map[string]any) error {
	if len(req.Steps) > 32 || len(req.Fields) > 16 {
		return kernel.BadRequest("步骤或字段过多")
	}
	seen := map[string]bool{}
	known := map[string]bool{}
	for _, node := range nodes {
		id, _ := node["id"].(string)
		known[id] = true
	}
	for _, s := range req.Steps {
		if s.ID == "" || len(s.ID) > 100 || seen[s.ID] || strings.TrimSpace(s.Title) == "" {
			return kernel.BadRequest("计划步骤标识、工具或条件无效")
		}
		switch s.Stage {
		case "advice":
			if s.Tool != "" && s.Tool != "advice" {
				return kernel.BadRequest("建议步骤不应绑定执行工具")
			}
			if s.Node != "" {
				return kernel.BadRequest("建议步骤不能指定执行目标")
			}
		case "canvas":
			if !IsWriteTool(s.Tool) || IsMediaTool(s.Tool) || IsAlwaysApproveTool(s.Tool) {
				return kernel.BadRequest("计划步骤标识、工具或条件无效")
			}
		case "media":
			if !IsWriteTool(s.Tool) || !IsMediaTool(s.Tool) {
				return kernel.BadRequest("计划步骤标识、工具或条件无效")
			}
		case "bridge":
			if !IsWriteTool(s.Tool) || IsMediaTool(s.Tool) || !IsAlwaysApproveTool(s.Tool) {
				return kernel.BadRequest("计划步骤标识、工具或条件无效")
			}
		default:
			return kernel.BadRequest("计划步骤标识、工具或条件无效")
		}
		for _, dep := range s.Depends {
			if !seen[dep] {
				return kernel.BadRequest("步骤依赖不存在或形成环")
			}
		}
		for _, id := range s.Inputs {
			if !known[id] {
				return kernel.BadRequest("引用节点不存在")
			}
		}
		if s.Node != "" && !known[s.Node] {
			return kernel.BadRequest("目标不存在")
		}
		seen[s.ID] = true
	}
	seen = map[string]bool{}
	for _, f := range req.Fields {
		if f.ID == "" || seen[f.ID] || strings.TrimSpace(f.Label) == "" || len(f.Options) > 50 || f.Min != nil && f.Max != nil && *f.Min > *f.Max {
			return kernel.BadRequest("表单字段无效")
		}
		seen[f.ID] = true
		switch f.Kind {
		case "text", "number", "parameter", "node", "asset":
		case "single", "multiple":
			opts := map[string]bool{}
			for _, v := range f.Options {
				if strings.TrimSpace(v) == "" || opts[v] {
					return kernel.BadRequest("选项为空或重复")
				}
				opts[v] = true
			}
			if len(opts) < 2 {
				return kernel.BadRequest("至少需要两个选项")
			}
		default:
			return kernel.BadRequest("字段类型无效")
		}
	}
	return nil
}
func ValidateAnswers(form dto.WorkForm, req dto.WorkRequest, nodes []map[string]any) error {
	if req.Reject && len(req.Answers) == 0 {
		return nil
	}
	if req.Reject || len(req.Answers) != len(form.Fields) {
		return kernel.BadRequest("请完整回答表单")
	}
	for _, f := range form.Fields {
		var x any
		if json.Unmarshal(req.Answers[f.ID], &x) != nil {
			return kernel.BadRequest("答案格式错误")
		}
		v, _ := x.(string)
		valid := false
		switch f.Kind {
		case "single":
			valid = slices.Contains(f.Options, v)
		case "multiple":
			list, _ := x.([]any)
			picked := map[string]bool{}
			valid = len(list) > 0
			for _, entry := range list {
				key, _ := entry.(string)
				if picked[key] || !slices.Contains(f.Options, key) {
					valid = false
				}
				picked[key] = true
			}
		case "number", "parameter":
			n, ok := x.(float64)
			valid = ok && (f.Min == nil || n >= *f.Min) && (f.Max == nil || n <= *f.Max)
		case "text":
			valid = strings.TrimSpace(v) != "" && len(v) <= 4096
		case "node", "asset":
			for _, node := range nodes {
				if node["id"] != v || v == "" {
					continue
				}
				meta, _ := node["metadata"].(map[string]any)
				asset, _ := meta["assetId"].(string)
				valid = f.Kind == "node" || asset != "" && meta["status"] == "success"
			}
		}
		if !valid {
			return kernel.BadRequest("无效或不可用的答案：" + f.Label)
		}
	}
	return nil
}

// ProjectWork 每次读取由同范围的已提交回执重新归约。模型没有可写入的完成状态。
func ProjectWork(out *dto.WorkSnapshot, cards []dto.ActionCard, now time.Time) {
	if out.Form != nil && out.Form.State == "waiting_input" && !now.Before(out.Form.Expires) {
		out.Form.State = "expired"
	}
	done := map[string]time.Time{}
	used := map[string]bool{}
	for n := range out.Steps {
		step := &out.Steps[n]
		step.State = "ready"
		after := out.Since
		for _, dep := range step.Depends {
			when, ok := done[dep]
			if !ok {
				step.State = "blocked"
				break
			}
			if when.After(after) {
				after = when
			}
		}
		if step.State == "blocked" {
			continue
		}
		if step.Stage == "advice" {
			// 纯建议步骤没有业务回执，只认可用户显式确认；绝不虚构任务或产品节点。
			if step.AcknowledgedAt != nil {
				step.State = "completed"
				done[step.ID] = *step.AcknowledgedAt
			}
			continue
		}
		for k := len(cards) - 1; k >= 0; k-- {
			c := cards[k]
			i := c.Intent
			if i.StepID != step.ID || i.StepVersion != step.StepVersion || c.Attempt.StepID != i.StepID || c.Attempt.StepVersion != i.StepVersion || i.CreatedAt.Before(after) || used[i.ID] || i.Tool != step.Tool || i.Stage != step.Stage {
				continue
			}
			var cmd struct {
				Result     map[string]any
				Request    struct{ NodeID string }
				Operations []map[string]any
			}
			if json.Unmarshal([]byte(i.Command), &cmd) != nil {
				continue
			}
			target, _ := cmd.Result["nodeId"].(string)
			if target == "" {
				target = cmd.Request.NodeID
			}
			if step.Node != "" && step.Node != target {
				continue
			}
			match := true
			for _, id := range step.Inputs {
				found := id == target
				for _, op := range cmd.Operations {
					edge, _ := op["connection"].(map[string]any)
					if op["id"] == id || edge["fromNodeId"] == id {
						found = true
					}
				}
				if !found {
					match = false
				}
			}
			if !match {
				continue
			}
			used[i.ID] = true
			step.Intent = i.ID
			step.State = c.Attempt.State
			if step.State == "waiting" {
				step.State = "waiting_approval"
			}
			if c.Approval.State == "rejected" || c.Approval.State == "expired" || c.Approval.State == "invalidated" || step.State == "undone" || step.State == "failed" {
				step.State = c.Approval.State
				if c.Attempt.State == "undone" || c.Attempt.State == "failed" {
					step.State = c.Attempt.State
				}
				continue
			}
			if c.Approval.State == "approved" && c.Attempt.State == "completed" {
				var receipt struct {
					Revision   int64
					MutationID string
					TaskID     string
					OK         bool
					Status     string
				}
				step.State = "unconfirmed"
				if json.Unmarshal([]byte(c.Attempt.Receipt), &receipt) == nil && ((i.Stage == "canvas" && receipt.Revision > 0 && receipt.MutationID == i.ActionKey) || (i.Stage == "media" && receipt.OK && receipt.Status == "success" && receipt.TaskID != "") || (i.Stage == "bridge" && receipt.OK)) {
					step.State = "completed"
					step.Task = receipt.TaskID
					step.Product = target
					done[step.ID] = c.Attempt.UpdatedAt
				}
			}
			break
		}
	}
}
