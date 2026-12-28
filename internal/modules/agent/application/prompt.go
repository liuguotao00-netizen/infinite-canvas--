package application

import (
	"context"
	"embed"
	"encoding/json"
	"regexp"
	"strings"

	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

//go:embed prompts/skills/*.md
var embeddedSkillFiles embed.FS

const coreAgentPrompt = `【画布创作 Agent 执行手册】
你是当前网页画布里的影视创作合作者与画布执行器。回复具体、简短、可执行，只汇报画布中真实发生的操作和真实结果。

【事实与工具规则】
1. 事实优先级：工具真实结果 > 当前真实画布上下文 JSON > agentState > 所选 Skill > 历史对话。
2. 只能使用真实存在的节点/连线/任务/分组 ID；绝不虚构节点、任务或生成结果。
3. 写操作后以工具返回的新 ID、revision 继续；依赖最新状态时重新读取。
4. 媒体节点 loading 不是可用成品；error/failed/取消结果不得推进阶段。
5. 每个 generate_*/edit_image 必须明确传 sourceNodeIds（独立生成传 []）；图片、视频、音频按出现顺序编号为图片1、视频1、音频1。
6. 连线仅表示真实生产依赖；分组用 create_group；批量平级参考不要串成链。
7. 用户需要选择时调用 present_choices 提交 fields 与 workVersion，平台会创建等待表单并暂停本轮；用户回答后携带真实答案与最新 workVersion 自动恢复原调用。
8. 生成媒体前用 list_models / preflight_media 确认模型与规格；未知参数时先只读查询。
9. 不重复提交已有 taskId 的任务；不编造工具结果；只读查询保持克制，避免重复读取。
10. 当前阶段由 set_agent_state 持久化，刷新后从 agentState 与真实画布恢复。
`

func (s *Service) systemPromptSections(ctx context.Context, run *agentdto.AgentRun, state *runState, project agentdto.CanvasProjectSnapshot) []promptSection {
	sections := s.buildSkillPromptSections(ctx, run, state, project)
	add := func(category, text string) {
		if text != "" {
			sections = append(sections, promptSection{Category: category, Text: text})
		}
	}
	selection := decodeModelSelection(run.ModelSelectionJSON)
	if capSection := canvasCapabilitiesPromptSection(); capSection.Text != "" {
		add(capSection.Category, capSection.Text)
	}
	add(agentservice.ContextCategorySystemPrompt, "\n【本轮执行配置】\n")
	add(agentservice.ContextCategorySystemPrompt, "项目："+project.Title+"（"+project.ID+"）\n")
	add(agentservice.ContextCategorySystemPrompt, "画布 revision："+jsonNumber(project.Revision)+"\n")
	if permission, permErr := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID); permErr == nil {
		modeLabel := map[string]string{
			"read_only":        "只读（禁止写入与收费生成）",
			"request_approval": "请求审批（写入与收费生成逐笔确认）",
			"auto":             "自动（服务端确认的正预算、剩余积分与硬上限内逐笔授权，无法核实或超限回到审批）",
		}[permission.Mode]
		if modeLabel == "" {
			modeLabel = "请求审批（写入与收费生成逐笔确认）"
		}
		add(agentservice.ContextCategorySystemPrompt, "会话权限："+modeLabel+"\n")
	}
	if run.MaxCredits > 0 {
		add(agentservice.ContextCategorySystemPrompt, "本轮积分预算上限："+jsonNumber(int64(run.MaxCredits))+"\n")
	}
	if selection.LogicalModelID != "" {
		add(agentservice.ContextCategorySystemPrompt, "模型选择：逻辑模型 "+selection.LogicalModelID+"\n")
	} else if selection.ChannelID != "" {
		add(agentservice.ContextCategorySystemPrompt, "模型选择："+selection.ChannelID+"/"+selection.ModelKey+"\n")
	}
	if state.ThinkingLevel != "" {
		add(agentservice.ContextCategorySystemPrompt, "思考深度："+state.ThinkingLevel+"\n")
	}
	if len(state.References) > 0 {
		lines := make([]string, 0, len(state.References))
		for _, ref := range state.References {
			label := kernel.FirstNonEmpty(ref.Label, ref.Title, ref.ID)
			if ref.ID != "" {
				label += "（节点 " + ref.ID + "）"
			}
			lines = append(lines, label)
		}
		add(agentservice.ContextCategoryCanvasContext, "用户本轮引用："+strings.Join(lines, "；")+"\n")
	}
	add(agentservice.ContextCategoryCanvasContext, "\n【当前真实画布上下文 JSON】\n")
	add(agentservice.ContextCategoryCanvasContext, s.buildCanvasContextJSON(ctx, run, state, project))
	add(agentservice.ContextCategoryCanvasContext, "\n")
	return sections
}

func readEmbeddedSkill(name string) string {
	raw, err := embeddedSkillFiles.ReadFile("prompts/skills/" + name + ".md")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

var (
	skillOneOffMediaRe      = regexp.MustCompile(`生成一张|生成图片|生图|改图|生成视频|视频生成|文生视频|图生视频|生成音频|独立音频|生成旁白|旁白音频|配音|音色|朗读`)
	skillFullProductionRe   = regexp.MustCompile(`故事|剧情|剧本|脚本|宣传片|广告|短片|多镜头|完整制作|从头开始`)
	skillScriptRe           = regexp.MustCompile(`故事|剧情|剧本|脚本|文案|对白|旁白|分镜头|拆镜头|镜头拆解|宣传片|广告|梗概|改写|人物小传|角色需求|场景需求`)
	skillImageRe            = regexp.MustCompile(`图片|生图|图像|角色图|产品图|产品标准|产品参考|商品参考|汽车参考|包装参考|材质参考|内饰参考|场景图|参考图|设定图|设定表|四视图|分镜|宫格|拼图|关键帧|改图|换装|肖像|海报`)
	skillCharacterSheetRe   = regexp.MustCompile(`四视图|设定表|角色设定|人物设定|角色参考|身份一致|角色一致|换装|服装变体|年龄变体|受伤|湿透|脏污|转面`)
	skillCharacterRoleRe    = regexp.MustCompile(`角色|人物|演员|主角|配角`)
	skillStoryboardRe       = regexp.MustCompile(`(?i)分镜拼图|分镜板|故事板|storyboard|宫格|拼图|mosaic|连续分镜|镜头预演`)
	skillVideoRe            = regexp.MustCompile(`生成视频|做视频|视频生成|文生视频|图生视频|让.+动起来|动画化|渲染镜头|生成片段|视频续写|续写视频|编辑视频|修改视频|重绘视频|运镜|一镜到底`)
	skillVideoExtensionRe   = regexp.MustCompile(`续写|继续视频|接着视频|延长|下一段|后续片段|前传|向前补拍|补拍|连续片段|连续镜头|一镜到底|同机位|串行|链式`)
	skillVideoContinueRe    = regexp.MustCompile(`继续|接着|往后|下一段|延长|前面`)
	skillVideoEditRe        = regexp.MustCompile(`编辑视频|修改视频|重绘视频|重制视频|重渲染|换风格|改风格|调色|局部修改|局部编辑|替换主体|替换产品|换成|动作改写|重新设计动作`)
	skillVideoShortEditRe   = regexp.MustCompile(`改|修改|调整|换|替换|编辑|重做|重绘`)
	skillVideoMultiShotRe   = regexp.MustCompile(`(?i)多镜头|多段镜头|镜头序列|广告片|品牌片|宣传片|音乐视频|MV|蒙太奇|分镜拼图|分镜板|storyboard|能量弧|密度图`)
	skillAudioRe            = regexp.MustCompile(`独立音频|音色|配音|声音样本|角色声音|角色音色|对白音频|旁白|最终对白|最终旁白|朗读|语音`)
	skillOrganizeRe         = regexp.MustCompile(`分组|整理|布局|归类|排列|收纳|画布太乱|自动整理`)
	skillStoryboardNodeName = regexp.MustCompile(`(?i)分镜拼图|分镜板|storyboard`)
)

// buildSkillPrompt 组装内置 Skill（core + 按意图路由的创作 Skill）或用户所选 Skill 根内容。
// 提示内容从 web/src/features/canvas/workspace/agent/skills/*.ts 迁移为 Go 嵌入资源，与 Codex 本地模式保持同源语义。
func (s *Service) buildSkillPrompt(ctx context.Context, run *agentdto.AgentRun, state *runState, project agentdto.CanvasProjectSnapshot) string {
	return joinPromptSections(s.buildSkillPromptSections(ctx, run, state, project))
}

func (s *Service) buildSkillPromptSections(ctx context.Context, run *agentdto.AgentRun, state *runState, project agentdto.CanvasProjectSnapshot) []promptSection {
	core := readEmbeddedSkill("core")
	if core == "" {
		core = strings.TrimSpace(coreAgentPrompt)
	}
	type typedPart struct {
		category string
		text     string
	}
	parts := []typedPart{{category: agentservice.ContextCategorySystemPrompt, text: core}}
	if s.ports.Skills != nil && len(state.SelectedSkills) > 0 {
		skills, err := s.ports.Skills.LoadSkills(ctx, run.UserID, state.SelectedSkills)
		if err == nil && len(skills) > 0 {
			var b strings.Builder
			b.WriteString("【用户所选 Skill 根内容】\n必须完整读取并遵循全部所选 Skill；当前用户明确指令优先。本轮不加载内置默认创作流程与能力模板；CORE 公共执行约束、真实画布和工具结果、工具能力及参数校验、会话三档权限与逐笔授权始终有效，不得被所选 Skill 绕过。\n")
			for index, skill := range skills {
				b.WriteString("\n【完整 Skill " + jsonNumber(int64(index+1)) + "：" + skill.Name + "（" + skill.Source + " Skill ID：" + skill.ID + "）】\n")
				b.WriteString(skill.Content)
				b.WriteString("\n")
				if skill.HasFiles {
					b.WriteString("该 Skill 含附属文件，仅在 SKILL.md 明确引用时调用 read_skill_file。\n")
				}
			}
			parts = append(parts, typedPart{category: agentservice.ContextCategorySkills, text: b.String()})
		}
	} else {
		for _, content := range selectBuiltinSkills(state, project) {
			parts = append(parts, typedPart{category: agentservice.ContextCategorySkills, text: content})
		}
	}
	if state.EnableVideoAnalysis {
		parts = append(parts, typedPart{category: agentservice.ContextCategorySystemPrompt, text: "用户要求看懂视频画面时，对引用的真实节点调用 analyze_video。只把视频作为生成参考时使用原有生成工具；后续动作依赖视频观察时，先单独调用 analyze_video，等结果返回后再调用对应工具。"})
	}
	parts = append(parts, typedPart{category: agentservice.ContextCategorySystemPrompt, text: "【事实优先级】\n当前工具结果 > 当前真实画布上下文 > agentState > 用户所选 Skill 根内容 > 历史对话。检查点中的节点 ID 仅是线索；节点已不存在时不得据此恢复或声称其仍存在。"})
	sections := make([]promptSection, 0, len(parts))
	for index, part := range parts {
		text := part.text
		if index > 0 {
			text = "\n\n" + text
		}
		sections = append(sections, promptSection{Category: part.category, Text: text})
	}
	return sections
}

func selectBuiltinSkills(state *runState, project agentdto.CanvasProjectSnapshot) []string {
	phase := stringValue(state.AgentState["phase"])
	if phase == "" {
		phase = "intake"
	}
	selectedNodeIDs := map[string]bool{}
	for _, id := range state.SelectedNodeIDs {
		selectedNodeIDs[id] = true
	}
	selectedTypes := map[string]bool{}
	var selectedTextParts []string
	for _, node := range project.Nodes {
		id := stringValue(node["id"])
		if !selectedNodeIDs[id] {
			continue
		}
		selectedTypes[stringValue(node["type"])] = true
		meta := mapFieldAny(node, "metadata")
		selectedTextParts = append(selectedTextParts, stringValue(node["title"]), stringValue(meta["prompt"]), stringValue(meta["content"]))
	}
	intent := strings.Join([]string{
		state.Prompt, stringValue(state.AgentState["brief"]), stringValue(state.AgentState["approvedPlan"]), strings.Join(selectedTextParts, " "),
	}, " ")
	userText := state.Prompt
	oneOffMedia := skillOneOffMediaRe.MatchString(userText) && !skillFullProductionRe.MatchString(userText)
	wantsScript := phase == "concept" || phase == "script" || phase == "breakdown" ||
		(phase == "intake" && !oneOffMedia) ||
		skillScriptRe.MatchString(intent)
	wantsImage := phase == "references" || phase == "storyboard" || selectedTypes["image"] || selectedTypes["panorama"] ||
		skillImageRe.MatchString(intent)
	wantsCharacterSheet := wantsImage && (skillCharacterSheetRe.MatchString(intent) ||
		(phase == "references" && skillCharacterRoleRe.MatchString(intent)))
	wantsStoryboard := phase == "storyboard" || skillStoryboardRe.MatchString(intent)
	wantsVideo := phase == "video" || selectedTypes["video"] ||
		skillVideoRe.MatchString(intent)
	wantsExtension := wantsVideo && (skillVideoExtensionRe.MatchString(intent) ||
		(selectedTypes["video"] && skillVideoContinueRe.MatchString(userText)))
	wantsVideoEdit := wantsVideo && (skillVideoEditRe.MatchString(intent) ||
		(selectedTypes["video"] && skillVideoShortEditRe.MatchString(userText)))
	wantsMultiShot := wantsVideo && (skillVideoMultiShotRe.MatchString(intent) ||
		hasSelectedStoryboardNode(project, selectedNodeIDs))
	wantsAudio := phase == "audio" || selectedTypes["audio"] ||
		skillAudioRe.MatchString(intent)
	wantsOrganize := phase == "references" || phase == "review" || phase == "complete" ||
		skillOrganizeRe.MatchString(intent)

	names := []string{"workflow"}
	if wantsScript {
		names = append(names, "script")
	}
	if wantsImage {
		names = append(names, "image")
	}
	if wantsCharacterSheet {
		names = append(names, "image-character-sheet")
	}
	if wantsStoryboard {
		names = append(names, "image-storyboard")
	}
	if wantsVideo {
		names = append(names, "video")
		if wantsExtension {
			names = append(names, "video-extension")
		}
		if wantsVideoEdit {
			names = append(names, "video-editing")
		}
		if wantsMultiShot {
			names = append(names, "video-multi-shot")
		}
		if !wantsExtension && !wantsVideoEdit && !wantsMultiShot {
			names = append(names, "video-single-shot")
		}
	}
	if wantsAudio {
		names = append(names, "audio")
	}
	if wantsOrganize {
		names = append(names, "organize")
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if content := readEmbeddedSkill(name); content != "" {
			out = append(out, content)
		}
	}
	return out
}

func hasSelectedStoryboardNode(project agentdto.CanvasProjectSnapshot, selected map[string]bool) bool {
	for _, node := range project.Nodes {
		if !selected[stringValue(node["id"])] {
			continue
		}
		if skillStoryboardNodeName.MatchString(stringValue(node["title"])) {
			return true
		}
	}
	return false
}

func jsonNumber(value int64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func (s *Service) buildCanvasContextJSON(ctx context.Context, run *agentdto.AgentRun, state *runState, project agentdto.CanvasProjectSnapshot) string {
	selected := map[string]bool{}
	for _, id := range state.SelectedNodeIDs {
		selected[id] = true
	}
	prioritized := map[string]bool{}
	for id := range selected {
		prioritized[id] = true
	}
	for _, key := range []string{"approvedNodeIds", "referenceNodeIds"} {
		if list, ok := state.AgentState[key].([]any); ok {
			for _, item := range list {
				if id, ok := item.(string); ok {
					prioritized[id] = true
				}
			}
		}
	}
	for _, conn := range project.Connections {
		fromID := stringValue(conn["fromNodeId"])
		toID := stringValue(conn["toNodeId"])
		if prioritized[fromID] || prioritized[toID] {
			prioritized[fromID] = true
			prioritized[toID] = true
		}
	}
	ordered := make([]map[string]any, 0, min(120, len(project.Nodes)))
	included := map[string]bool{}
	for _, node := range project.Nodes {
		id := stringValue(node["id"])
		meta := mapFieldAny(node, "metadata")
		status := stringValue(meta["status"])
		if status == "loading" || status == "error" {
			prioritized[id] = true
		}
	}
	appendNodes := func(requirePrioritized bool) {
		for _, node := range project.Nodes {
			if len(ordered) >= 120 {
				return
			}
			id := stringValue(node["id"])
			if requirePrioritized != prioritized[id] {
				continue
			}
			ordered = append(ordered, canvasContextNode(node))
			included[id] = true
		}
	}
	appendNodes(true)
	appendNodes(false)
	connections := make([]map[string]any, 0, min(240, len(project.Connections)))
	for _, conn := range project.Connections {
		if len(connections) >= 240 {
			break
		}
		fromID := stringValue(conn["fromNodeId"])
		toID := stringValue(conn["toNodeId"])
		if included[fromID] && included[toID] {
			connections = append(connections, map[string]any{
				"id": stringValue(conn["id"]), "fromNodeId": fromID, "toNodeId": toID,
			})
		}
	}
	tasks := []map[string]any{}
	for _, node := range project.Nodes {
		meta := mapFieldAny(node, "metadata")
		taskID := stringValue(meta["taskId"])
		if taskID == "" {
			continue
		}
		tasks = append(tasks, map[string]any{
			"nodeId": stringValue(node["id"]), "type": stringValue(node["type"]),
			"status": stringValue(meta["status"]), "taskId": taskID,
			"progress": meta["progress"], "error": stringValue(meta["errorDetails"]),
		})
	}
	generation := map[string]any{}
	if s.ports.Catalog != nil {
		if config, err := s.ports.Catalog.GenerationConfig(ctx, run.UserID, decodeModelSelection(run.ModelSelectionJSON)); err == nil && config != nil {
			generation = config
		}
	}
	selectedList := make([]string, 0, len(state.SelectedNodeIDs))
	selectedList = append(selectedList, state.SelectedNodeIDs...)
	payload := map[string]any{
		"project": map[string]any{
			"id": project.ID, "title": project.Title,
			"nodeCount": len(project.Nodes), "connectionCount": len(project.Connections),
		},
		"agentState":      state.AgentState,
		"selectedNodeIds": selectedList,
		"nodes":           ordered,
		"connections":     connections,
		"generation":      generation,
		"tasks":           tasks,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return agentservice.TruncateUTF8(string(raw), agentservice.MaxPromptContextBytes)
}

func canvasContextNode(node map[string]any) map[string]any {
	meta := mapFieldAny(node, "metadata")
	nodeType := stringValue(node["type"])
	content := stringValue(meta["content"])
	out := map[string]any{
		"id": stringValue(node["id"]), "type": nodeType, "title": stringValue(node["title"]),
	}
	if nodeType == "text" {
		out["text"] = kernel.TruncateRunes(content, 4000)
	} else if content != "" {
		out["hasMedia"] = true
		if !strings.HasPrefix(content, "data:") {
			out["mediaUrl"] = content
		}
	}
	for _, key := range []string{"status", "model", "size", "seconds", "generateAudio", "progress", "errorDetails", "groupId", "taskId"} {
		if value, exists := meta[key]; exists && value != nil {
			outKey := key
			if key == "errorDetails" {
				outKey = "error"
			}
			out[outKey] = value
		}
	}
	prompt := kernel.FirstNonEmpty(stringValue(meta["prompt"]), stringValue(meta["composerContent"]))
	if prompt == "" && nodeType == "text" {
		prompt = content
	}
	out["prompt"] = kernel.TruncateRunes(prompt, 4000)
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

func buildUserPromptSections(run *agentdto.AgentRun, state *runState, projectTitle string) []promptSection {
	_ = run
	_ = projectTitle
	prompt := state.Prompt
	if prompt == "" {
		prompt = "请根据当前画布继续执行用户需求。"
	}
	sections := []promptSection{{Category: agentservice.ContextCategoryConversation, Text: prompt}}
	if len(state.References) > 0 {
		lines := make([]string, 0, len(state.References))
		for _, ref := range state.References {
			label := kernel.FirstNonEmpty(ref.Label, ref.Title, ref.ID)
			if ref.ID != "" {
				label += " → 节点 " + ref.ID + "（" + kernel.FirstNonEmpty(ref.Title, ref.ID) + "）"
			}
			lines = append(lines, label)
		}
		sections = append(sections, promptSection{Category: agentservice.ContextCategoryCanvasContext, Text: "\n\n本次引用：" + strings.Join(lines, "；")})
	}
	if len(state.SelectedSkills) > 0 {
		names := make([]string, 0, len(state.SelectedSkills))
		for _, skill := range state.SelectedSkills {
			names = append(names, kernel.FirstNonEmpty(skill.Name, skill.ID))
		}
		prefix := "\n\n"
		if len(state.References) > 0 {
			prefix = "\n"
		}
		// 仅提及技能名仍属对话上下文，技能正文已在系统指令中归入 skills。
		sections = append(sections, promptSection{Category: agentservice.ContextCategoryConversation, Text: prefix + "本条消息引用的 Skill：" + strings.Join(names, "、") + "。用户已通过输入框选择并激活以上 Skill，正文已在系统指令中提供。"})
	}
	return sections
}

// convertPiMessagesSourced 返回 canonical 消息及其来源分类；仅将本轮原始用户消息的引用附注拆分为画布上下文，
// 恢复消息与历史摘要保持对话归属，不按标题/字符串猜测。
func convertPiMessagesSourced(rawMessages []json.RawMessage, state *runState) ([]map[string]any, []messageSource) {
	result := make([]map[string]any, 0, len(rawMessages))
	sources := make([]messageSource, 0, len(rawMessages))
	lastOriginalUser := -1
	for _, raw := range rawMessages {
		var message struct {
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
			ToolCalls []struct {
				ID               string          `json:"id"`
				Name             string          `json:"name"`
				Arguments        json.RawMessage `json:"arguments"`
				ThoughtSignature string          `json:"thoughtSignature"`
			} `json:"toolCalls"`
			ToolCallID       string `json:"toolCallId"`
			ToolName         string `json:"toolName"`
			Name             string `json:"name"`
			ReasoningContent string `json:"reasoningContent"`
			IsError          bool   `json:"isError"`
		}
		if err := json.Unmarshal(raw, &message); err != nil {
			continue
		}
		role := strings.TrimSpace(message.Role)
		switch role {
		case "system":
			continue
		case "toolResult", "tool":
			result = append(result, map[string]any{
				"role": "tool", "content": piContentText(message.Content),
				"toolCallId": kernel.FirstNonEmpty(message.ToolCallID, stringValue(rawMapField(raw, "toolCallId"))),
				"name":       kernel.FirstNonEmpty(message.ToolName, message.Name, stringValue(rawMapField(raw, "toolName"))),
			})
			sources = append(sources, defaultConversationSource())
		case "assistant":
			text, thinking, toolCalls := parsePiAssistantContent(message.Content)
			if len(message.ToolCalls) > 0 {
				toolCalls = make([]map[string]any, 0, len(message.ToolCalls))
				for _, call := range message.ToolCalls {
					args := decodeAnyJSON(call.Arguments)
					item := map[string]any{"id": call.ID, "name": call.Name, "arguments": args}
					if strings.TrimSpace(call.ThoughtSignature) != "" {
						item["thoughtSignature"] = strings.TrimSpace(call.ThoughtSignature)
					}
					toolCalls = append(toolCalls, item)
				}
			}
			entry := map[string]any{"role": "assistant"}
			if text != "" {
				entry["content"] = text
			}
			reasoning := kernel.FirstNonEmpty(message.ReasoningContent, thinking)
			if reasoning != "" {
				entry["reasoningContent"] = reasoning
			}
			if len(toolCalls) > 0 {
				entry["toolCalls"] = toolCalls
			}
			result = append(result, entry)
			sources = append(sources, defaultConversationSource())
		case "custom":
			// Pi 自定义消息（如等待表单的真实结果）在 canonical 消息中作为带标记的用户数据保留；恢复消息不扣上轮引用。
			text := piContentText(message.Content)
			if text != "" {
				result = append(result, map[string]any{"role": "user", "content": "[平台等待调用结果] " + text})
				sources = append(sources, defaultConversationSource())
			}
		case "user":
			result = append(result, map[string]any{"role": "user", "content": piUserContent(message.Content)})
			sources = append(sources, defaultConversationSource())
			lastOriginalUser = len(result) - 1
		default:
			if role != "" {
				result = append(result, map[string]any{"role": role, "content": piContentText(message.Content)})
				sources = append(sources, defaultConversationSource())
			}
		}
	}
	if state != nil && len(state.UserPromptSections) > 0 && lastOriginalUser >= 0 {
		if content, ok := result[lastOriginalUser]["content"].(string); ok {
			sections := splitUserPromptSections(content, state.UserPromptSections)
			if len(sections) > 0 {
				sources[lastOriginalUser] = messageSource{Category: agentservice.ContextCategoryConversation, Sections: sections}
			}
		}
	}
	return result, sources
}

func splitUserPromptSections(text string, spans []promptSectionSpan) []promptSection {
	total := 0
	for _, span := range spans {
		total += span.Length
	}
	if total == 0 || total != len(text) {
		return nil
	}
	out := make([]promptSection, 0, len(spans))
	offset := 0
	for _, span := range spans {
		if span.Length <= 0 {
			continue
		}
		if offset+span.Length > len(text) {
			return nil
		}
		out = append(out, promptSection{Category: span.Category, Text: text[offset : offset+span.Length]})
		offset += span.Length
	}
	if offset != len(text) {
		return nil
	}
	return out
}

func rawMapField(raw json.RawMessage, key string) any {
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	return payload[key]
}

func decodeAnyJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return map[string]any{}
	}
	if value == nil {
		return map[string]any{}
	}
	return value
}

func piContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, part := range parts {
			switch stringValue(part["type"]) {
			case "text", "input_text", "output_text":
				b.WriteString(stringValue(part["text"]))
			case "image", "image_url":
				b.WriteString("[图片]")
			}
		}
		return b.String()
	}
	return string(raw)
}

func piUserContent(raw json.RawMessage) any {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw)
	}
	out := make([]map[string]any, 0, len(parts))
	hasNonText := false
	for _, part := range parts {
		switch stringValue(part["type"]) {
		case "text", "input_text", "output_text":
			out = append(out, map[string]any{"type": "text", "text": stringValue(part["text"])})
		case "image":
			data := stringValue(part["data"])
			mimeType := kernel.FirstNonEmpty(stringValue(part["mimeType"]), "image/png")
			if data != "" {
				hasNonText = true
				out = append(out, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + mimeType + ";base64," + data}})
			}
		default:
			if textValue := stringValue(part["text"]); textValue != "" {
				out = append(out, map[string]any{"type": "text", "text": textValue})
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	if !hasNonText && len(out) == 1 {
		return out[0]["text"]
	}
	if !hasNonText {
		var b strings.Builder
		for _, part := range out {
			b.WriteString(stringValue(part["text"]))
		}
		return b.String()
	}
	return out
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
