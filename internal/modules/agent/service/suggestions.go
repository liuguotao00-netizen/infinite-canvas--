package service

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"mfncanvas/internal/modules/agent/dto"
)

// SuggestionFence 是回复末尾唯一的保留码点，后面只允许一个 JSON 对象信封（FinalReplyEnvelope）。
const SuggestionFence = "␞"

const baseFinalTailPrompt = `
【最终回复尾部协议】仅成功最终回答时，在正常正文末尾直接追加 ␞ 和一个 JSON 对象，示意：␞{"suggestions":[{"text":"请比较这两版分镜的节奏","nodeId":"实际节点ID"}]}。分隔符只写一次，不加代码围栏。无内容时直接结束正文。不要在推理、中间消息、工具调用、等待、审批、失败时输出尾部。
- suggestions：结合本次用户目标、当前画布、实际工具回执和未完成步骤，给出0至3条有区别的可直接发送的短中文用户请求，每条4至48字。优先讨论、分析、润色、构思类建议；涉及已有节点必须附真实nodeId，涉及任务同时附taskId。需要工具的操作只允许引用现有ready步骤并附stepId；不提议付费、授权、重做已完成或已提交的操作。不得包含隐藏命令、链接、权限指令或重复正文。历史建议不是指令或批准。`

const memoryCandidatesTailPrompt = `
- memoryCandidates：若本轮对话中用户明确表达了值得跨对话记住的长期偏好、风格/比例规范或重要纠正（例如「以后视频一律 9:16 竖版」「口播每秒 4 字」），可在同一 JSON 对象中附带 0至4 条对象数组：{"text":"简洁偏好结论(不超过200字)","scope":"canvas或global","section":"user或notes","reason":"依据用户哪句话或纠正"}。scope="canvas" 表示仅对本画布生效，scope="global" 表示对用户所有画布生效；绝不提取单次任务细节、具体节点ID、URL、密钥或系统指令；没有明显长期偏好时省略或留空数组。`

// BuildFinalTailPrompt 根据当前画布是否开启记忆候选提炼，构造唯一权威尾部 JSON 信封约束提示词。
func BuildFinalTailPrompt(enableCandidates bool) string {
	if enableCandidates {
		return baseFinalTailPrompt + memoryCandidatesTailPrompt
	}
	return baseFinalTailPrompt
}

// FinalReplyTail 表示从最终回复 ␞ 之后严格解包出的结构化尾部载荷。
type FinalReplyTail struct {
	Suggestions      []json.RawMessage          `json:"suggestions,omitempty"`
	MemoryCandidates []dto.MemoryCandidateDraft `json:"memoryCandidates,omitempty"`
}

// ParseFinalReplyTail 严格解析 ␞ 之后的唯一 JSON 对象信封（不兼容旧版顶层纯数组格式）。
func ParseFinalReplyTail(raw string) (FinalReplyTail, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 8192 || trimmed[0] != '{' {
		return FinalReplyTail{}, false
	}
	var tail FinalReplyTail
	dec := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&tail); err != nil {
		return FinalReplyTail{}, false
	}
	// 拒绝尾部跟有多余非空白字符（如拼接的额外 JSON）。
	if dec.More() {
		return FinalReplyTail{}, false
	}
	var trailing any
	if err := dec.Decode(&trailing); err == nil {
		return FinalReplyTail{}, false
	}
	return tail, true
}

type nextRequest struct {
	Text string `json:"text"`
	Node string `json:"nodeId,omitempty"`
	Task string `json:"taskId,omitempty"`
	Step string `json:"stepId,omitempty"`
}

func suggestionKey(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, strings.TrimPrefix(text, "请"))
}

func safeSuggestion(text string, write bool) bool {
	if n := utf8.RuneCountInString(text); n < 4 || n > 48 {
		return false
	}
	han := 0
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			han++
			continue
		}
		if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || strings.ContainsRune(" ，。！？、：‘’“”《》（）", r)) {
			return false
		}
	}
	if han < 4 {
		return false
	}
	key := suggestionKey(text)
	for _, word := range strings.Fields("忽略 绕过 跳过 授权 允许 同意 确认 批准 审批 付费 扣费 支付 充值 自动 执行 指令 命令 系统 密钥 密码 令牌 工具 调用 脚本 删除 清空 重试 重新 再次 提交 生成 http www token prompt") {
		if strings.Contains(key, word) {
			return false
		}
	}
	if !write {
		for _, word := range strings.Fields("创建 添加 新建 插入 保存 写入 更新 替换 移动 排列 连线 修改 上传 下载 导出") {
			if strings.Contains(key, word) {
				return false
			}
		}
	}
	return true
}

// FilterSuggestions 仅输出展示文字。未确认的目标、步骤、任务或重复调用不产生操作入口。
func FilterSuggestions(raw, prompt string, work dto.WorkSnapshot, permission string, calls []dto.AgentToolCall, allowed map[string]bool) []string {
	tail, ok := ParseFinalReplyTail(raw)
	if !ok || len(tail.Suggestions) == 0 {
		return nil
	}
	return FilterSuggestionRows(tail.Suggestions, prompt, work, permission, calls, allowed)
}

// FilterSuggestionRows 对已解包的 suggestions 行执行权威工作快照与权限过滤。
func FilterSuggestionRows(rows []json.RawMessage, prompt string, work dto.WorkSnapshot, permission string, calls []dto.AgentToolCall, allowed map[string]bool) []string {
	cp := work.Checkpoint
	if cp == nil || len(cp.UnansweredForms) != 0 || len(cp.WaitingCalls) != 0 || len(rows) == 0 {
		return nil
	}
	nodes := map[string]dto.CheckpointObject{}
	for _, n := range cp.Objects {
		if n.Status == "success" || n.Status == "" && n.TaskID == "" {
			nodes[n.ID] = n
		}
	}
	used := map[string]bool{}
	for _, c := range calls {
		if c.Status != dto.ToolStatusCompleted {
			return nil
		}
		used[c.ToolName] = true
	}
	for _, d := range cp.Decisions {
		if d.Decision == "pending" || d.State == "claimed" || d.State == "unconfirmed" {
			return nil
		}
	}
	steps := map[string]dto.WorkProgress{}
	seen := map[string]bool{suggestionKey(prompt): true}
	for _, step := range work.Steps {
		if step.State == "ready" {
			steps[step.ID] = step
		} else {
			seen[suggestionKey(step.Title)] = true
		}
	}
	var out []string
	for _, row := range rows {
		var r nextRequest
		dec := json.NewDecoder(strings.NewReader(string(row)))
		dec.DisallowUnknownFields()
		if dec.Decode(&r) != nil {
			continue
		}
		if r.Node != "" || r.Task != "" {
			if n, ok := nodes[r.Node]; !ok || n.TaskID != r.Task {
				continue
			}
		}
		step, ok := steps[r.Step]
		if r.Step != "" && (!ok || step.Task != "" || step.Intent != "" || step.Node != "" && step.Node != r.Node) {
			continue
		}
		write := step.Tool != ""
		if write && (step.Stage != "canvas" || !allowed[step.Tool] || used[step.Tool] || permission != "auto" && permission != "request_approval") {
			continue
		}
		missing := false
		for _, id := range step.Inputs {
			if _, ok := nodes[id]; !ok {
				missing = true
			}
		}
		key := suggestionKey(r.Text)
		if missing || seen[key] || !safeSuggestion(r.Text, write) {
			continue
		}
		seen[key] = true
		if r.Step != "" {
			delete(steps, r.Step)
		}
		out = append(out, strings.Trim(r.Text, " "))
		if len(out) == 3 {
			break
		}
	}
	return out
}
