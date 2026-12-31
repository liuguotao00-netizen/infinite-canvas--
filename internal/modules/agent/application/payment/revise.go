package payment

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"mfncanvas/internal/platform/kernel"
)

// Revise 修改待审批的媒体操作参数并生成新意图版本；价格、预算与预检均由服务端重新计算。
// 关键修复：
//   - 显式写入 parent.Revision = project.Revision，确保画布发生无关编辑后重报价不会误报 400；
//   - 检测到模型切换时，自动清空 patch 与 selection 未显式传入的旧模型扩展偏好；
//   - 支持 generate_media_batch 批量审批卡通过 ReviseBatch 回调重算单价与总封顶。
func (s *Service) Revise(ctx context.Context, user string, req agentdto.ActionEditRequest) (agentdto.ActionCard, error) {
	var zero agentdto.ActionCard
	if user == "" || req.ProjectID == "" || req.ConversationID == "" || req.ApprovalID == "" || req.Version < 1 || req.Digest == "" {
		return zero, kernel.BadRequest("缺少审批版本信息")
	}
	if s.hooks.RequireActiveAccount != nil {
		if err := s.hooks.RequireActiveAccount(ctx, user); err != nil {
			return zero, err
		}
	}
	project, err := s.canvas.GetProject(ctx, user, req.ProjectID)
	if err != nil || project.ID != req.ProjectID {
		return zero, kernel.BadRequest("画布不可用")
	}
	cards, err := s.store.ActionCards(ctx, user, req.ProjectID, req.ConversationID, req.ApprovalID)
	if err != nil {
		return zero, err
	}
	if len(cards) != 1 || cards[0].Intent.Version != req.Version || cards[0].Intent.Digest != req.Digest {
		return zero, kernel.BadRequest("审批版本或归属不匹配")
	}
	old := cards[0]
	if old.Approval.State != "pending" || (old.Attempt.State != agentdto.AttemptStateWaiting && old.Attempt.State != agentdto.AttemptStateReady) {
		return zero, kernel.BadRequest("当前操作已不能修改，请刷新")
	}
	permission, err := s.store.Permission(ctx, user, req.ProjectID, req.ConversationID)
	if err != nil {
		return zero, err
	}
	if permission.Mode == "read_only" || permission.Version != old.Intent.PermissionVersion {
		return zero, kernel.BadRequest("会话权限已变化，请刷新")
	}
	if s.hooks.LoadToolPolicy != nil {
		policy, policyErr := s.hooks.LoadToolPolicy(ctx, old.Intent.RunID, user, "approval")
		if policyErr != nil {
			return zero, policyErr
		}
		if policy.Revision != old.Intent.PolicyRevision {
			return zero, kernel.BadRequest("工具策略已变化，请刷新")
		}
	}
	now := time.Now().UTC()
	parent := old.Intent
	parent.Version = old.Intent.Version + 1
	// 显式对齐当前画布版本，画布上的无关编辑不再导致重报价 400。
	parent.Revision = project.Revision
	parent.Command = ""

	var next agentdto.ActionCard
	switch {
	case old.Intent.Tool == "generate_media_batch":
		if s.hooks.ReviseBatch == nil {
			return zero, kernel.BadRequest("批量媒体重报价能力尚未就绪")
		}
		next, err = s.hooks.ReviseBatch(ctx, old, parent, req, project)
		if err != nil {
			return zero, err
		}
	case old.Intent.Stage == "media":
		var cmd Command
		if json.Unmarshal([]byte(old.Intent.Command), &cmd) != nil || len(cmd.Operations) == 0 || cmd.Request.NodeID == "" {
			return zero, kernel.BadRequest("冻结报价已损坏")
		}
		allowed := mediaToolAllowedProperties(parent.Tool)
		if len(allowed) == 0 {
			return zero, kernel.BadRequest("不支持重新报价的媒体工具")
		}
		args := mediaArgsFromFrozen(parent.Tool, cmd, project)
		selection := ApplyMediaRevision(parent.Tool, allowed, args, req.Args, req.Selection, cmd.Request.Selection, cmd.Request.Options, cmd.Request.NodeID)
		requestedCredits := cmd.Budget
		if cmd.Authorization.MaxCreditsMicrocredits > 0 {
			requestedCredits = MicrocreditsToCredits(cmd.Authorization.MaxCreditsMicrocredits)
		}
		maxTasks := cmd.Authorization.MaxGenerationTasks
		if maxTasks <= 0 {
			maxTasks = cmd.Request.MaxGenerationTasks
		}
		maxSecs := cmd.Authorization.MaxVideoSeconds
		if maxSecs <= 0 {
			maxSecs = cmd.Request.MaxVideoSeconds
		}
		if old.Intent.Runtime == "external" {
			if budget, found, readErr := s.store.GetTurnBudget(ctx, agentdto.ExternalTurnBudgetScopeKey(user, req.ProjectID, req.ConversationID)); readErr == nil && found && budget != nil {
				if budget.MaxCreditsMicrocredits > 0 {
					requestedCredits = MicrocreditsToCredits(budget.MaxCreditsMicrocredits)
				}
				if budget.MaxGenerationTasks > 0 {
					maxTasks = budget.MaxGenerationTasks
				}
				if budget.MaxVideoSeconds > 0 {
					maxSecs = budget.MaxVideoSeconds
				}
			}
		}
		proposal := MediaProposal{
			Args:               args,
			Selection:          selection,
			Turn:               cmd.Turn,
			Requested:          requestedCredits,
			MaxGenerationTasks: maxTasks,
			MaxVideoSeconds:    maxSecs,
		}
		next, _, err = s.Prepare(ctx, parent, proposal, nil)
		if err != nil {
			return zero, err
		}
	default:
		return zero, kernel.BadRequest("只有媒体生成操作支持重新报价")
	}

	if err := s.store.SupersedeAction(ctx, old, next, "用户修改了操作参数，旧版本已失效", now); err != nil {
		return zero, err
	}
	if old.Intent.Runtime == "api" && strings.TrimSpace(old.Intent.RunID) != "" && s.hooks.OnWaitingStagePending != nil {
		s.hooks.OnWaitingStagePending(ctx, old.Intent.RunID, &next, now)
	}
	return next, nil
}

func mediaToolAllowedProperties(toolName string) map[string]struct{} {
	def, ok := toolcatalog.Lookup(toolName)
	if !ok || def.InputSchema == nil {
		return nil
	}
	props, ok := def.InputSchema["properties"].(map[string]any)
	if !ok || len(props) == 0 {
		return nil
	}
	allowed := make(map[string]struct{}, len(props))
	for key := range props {
		allowed[key] = struct{}{}
	}
	return allowed
}

func mediaToolMode(toolName string) string {
	switch strings.TrimSpace(toolName) {
	case "generate_image", "edit_image":
		return "image"
	case "generate_video":
		return "video"
	case "generate_audio":
		return "audio"
	default:
		return ""
	}
}

// MediaArgsFromFrozen 从已冻结命令还原合法工具入参（供重报价与跨包测试校验）。
func MediaArgsFromFrozen(toolName string, cmd Command, p agentdto.CanvasProjectSnapshot) map[string]any {
	return mediaArgsFromFrozen(toolName, cmd, p)
}

func mediaArgsFromFrozen(toolName string, cmd Command, p agentdto.CanvasProjectSnapshot) map[string]any {
	allowed := mediaToolAllowedProperties(toolName)
	args := map[string]any{}
	if len(allowed) == 0 {
		return args
	}
	for key, value := range cloneObjectMap(cmd.Args) {
		if _, ok := allowed[key]; !ok || value == nil {
			continue
		}
		if key != "prompt" && isEmptyPlaceholderString(value) {
			continue
		}
		args[key] = value
	}
	if _, ok := allowed["nodeId"]; ok && strings.TrimSpace(cmd.Request.NodeID) != "" {
		args["nodeId"] = cmd.Request.NodeID
	}
	if _, ok := allowed["prompt"]; ok && stringValue(args["prompt"]) == "" && strings.TrimSpace(cmd.Request.Prompt) != "" {
		// 仅在冻结原始入参缺少 prompt 时才回退 cmd.Request.Prompt，
		// 避免把已拼接锚点锁词的 Request.Prompt 写回 args["prompt"] 导致重报价二次叠加锚点锁词。
		args["prompt"] = cmd.Request.Prompt
	}
	for _, key := range []string{"size", "count", "seconds", "generateAudio", "promptExtend", "outputFormat", "cameraFixed", "returnLastFrame", "voice", "instructions"} {
		if _, ok := allowed[key]; !ok {
			continue
		}
		value, exists := cmd.Request.Options[key]
		if !exists || value == nil || isEmptyPlaceholderString(value) {
			continue
		}
		if key == "count" {
			if n, ok := mediaArgsNumber(value); !ok || n < 1 {
				continue
			}
		}
		args[key] = value
	}
	if _, ok := allowed["seconds"]; ok {
		if _, exists := args["seconds"]; !exists {
			if n, ok := mediaArgsNumber(cmd.Request.Options["videoSeconds"]); ok && n > 0 {
				args["seconds"] = int(n)
			} else if cmd.Request.VideoSeconds > 0 {
				args["seconds"] = cmd.Request.VideoSeconds
			}
		}
	}
	if (stringValue(args["channelId"]) == "") != (stringValue(args["modelKey"]) == "") {
		delete(args, "channelId")
		delete(args, "modelKey")
	}
	hasSelectionArg := stringValue(args["logicalModelId"]) != "" || (stringValue(args["channelId"]) != "" && stringValue(args["modelKey"]) != "")
	if !hasSelectionArg {
		if logicalID := strings.TrimSpace(cmd.Request.Selection.LogicalModelID); logicalID != "" {
			if _, ok := allowed["logicalModelId"]; ok {
				args["logicalModelId"] = logicalID
			}
		} else if chID, mKey := strings.TrimSpace(cmd.Request.Selection.ChannelID), strings.TrimSpace(cmd.Request.Selection.ModelKey); chID != "" && mKey != "" {
			_, okCh := allowed["channelId"]
			_, okModel := allowed["modelKey"]
			if okCh && okModel {
				args["channelId"] = chID
				args["modelKey"] = mKey
			}
		}
	}
	if _, ok := allowed["sourceNodeIds"]; ok {
		if existing, exists := args["sourceNodeIds"]; !exists || existing == nil {
			sources := make([]string, 0)
			for _, conn := range p.Connections {
				if stringValue(conn["toNodeId"]) == cmd.Request.NodeID {
					if from := stringValue(conn["fromNodeId"]); from != "" {
						sources = append(sources, from)
					}
				}
			}
			args["sourceNodeIds"] = sources
		}
	}
	return args
}

func effectiveModelIdentity(sel agentdto.ModelSelection, mode string) (string, string, string) {
	if id := strings.TrimSpace(sel.LogicalModelID); id != "" {
		return id, "", ""
	}
	if ch, mk := strings.TrimSpace(sel.ChannelID), strings.TrimSpace(sel.ModelKey); ch != "" || mk != "" {
		return "", ch, mk
	}
	if mode != "" && sel.Media != nil {
		pref := sel.Media[mode]
		if id := strings.TrimSpace(pref.LogicalModelID); id != "" {
			return id, "", ""
		}
		if ch, mk := strings.TrimSpace(pref.ChannelID), strings.TrimSpace(pref.ModelKey); ch != "" || mk != "" {
			return "", ch, mk
		}
	}
	return "", "", ""
}

// ApplyMediaRevision 将用户修订入参安全合入重报价参数与媒体偏好：
//   - 检测到模型切换时，自动清空 patch 与 overrideSelection 未显式传入的旧模型扩展偏好
//     （Quality/Vquality/AudioFormat/AudioSpeed/Size/Seconds），避免旧模型专属档位污染新模型预检。
func ApplyMediaRevision(
	toolName string,
	allowed map[string]struct{},
	args map[string]any,
	patch map[string]any,
	overrideSelection *agentdto.ModelSelection,
	baseSelection agentdto.ModelSelection,
	frozenOptions map[string]any,
	frozenNodeID string,
) agentdto.ModelSelection {
	selection := cloneModelSelection(baseSelection)
	mode := mediaToolMode(toolName)
	baseLogical, baseCh, baseModel := effectiveModelIdentity(baseSelection, mode)
	var pref agentdto.MediaPreference
	if mode != "" && selection.Media != nil {
		pref = selection.Media[mode]
	}
	switch mode {
	case "image":
		if pref.Quality == "" {
			pref.Quality = stringValue(frozenOptions["quality"])
		}
	case "video":
		if pref.Vquality == "" {
			pref.Vquality = stringValue(frozenOptions["vquality"])
		}
		if pref.PromptExtend == nil {
			if b, ok := frozenOptions["promptExtend"].(bool); ok {
				val := b
				pref.PromptExtend = &val
			}
		}
		if pref.OutputFormat == "" {
			pref.OutputFormat = stringValue(frozenOptions["outputFormat"])
		}
		if pref.CameraFixed == nil {
			if b, ok := frozenOptions["cameraFixed"].(bool); ok {
				val := b
				pref.CameraFixed = &val
			}
		}
		if pref.ReturnLastFrame == nil {
			if b, ok := frozenOptions["returnLastFrame"].(bool); ok {
				val := b
				pref.ReturnLastFrame = &val
			}
		}
	case "audio":
		if pref.AudioFormat == "" {
			pref.AudioFormat = stringValue(frozenOptions["audioFormat"])
		}
		if pref.AudioSpeed == "" {
			pref.AudioSpeed = stringValue(frozenOptions["audioSpeed"])
		}
	}

	explicitPref := map[string]bool{}
	if overrideSelection != nil {
		topLogicalID := strings.TrimSpace(overrideSelection.LogicalModelID)
		topChannelID := strings.TrimSpace(overrideSelection.ChannelID)
		topModelKey := strings.TrimSpace(overrideSelection.ModelKey)
		hasTopModelOverride := topLogicalID != "" || topChannelID != "" || topModelKey != ""

		if overrideSelection.Media != nil {
			if selection.Media == nil {
				selection.Media = make(map[string]agentdto.MediaPreference, len(overrideSelection.Media))
			}
			for k, v := range overrideSelection.Media {
				if k != mode {
					selection.Media[k] = cloneMediaPreference(v)
					continue
				}
				if isZeroMediaPreference(v) {
					pref = agentdto.MediaPreference{}
					for _, optKey := range []string{"size", "seconds", "generateAudio", "promptExtend", "outputFormat", "cameraFixed", "returnLastFrame", "voice", "instructions"} {
						delete(args, optKey)
					}
					continue
				}
				mergeModeMediaPreference(&pref, &selection, allowed, args, v, hasTopModelOverride, explicitPref)
			}
		}
		if topLogicalID != "" {
			applyLogicalModelSelection(&selection, &pref, allowed, args, topLogicalID)
		} else if topChannelID != "" || topModelKey != "" {
			applyChannelModelSelection(&selection, &pref, allowed, args, topChannelID, topModelKey)
		}
	}

	patchHasLogical := stringValue(patch["logicalModelId"]) != ""
	patchHasChannel := stringValue(patch["channelId"]) != "" || stringValue(patch["modelKey"]) != ""
	for key, value := range patch {
		if _, ok := allowed[key]; ok {
			switch key {
			case "prompt":
				args["prompt"] = value
			case "sourceNodeIds":
				if value != nil {
					args["sourceNodeIds"] = value
				}
			case "logicalModelId", "channelId", "modelKey":
				applySelectionPatchKey(key, value, args, &selection, &pref)
			default:
				if value == nil || isEmptyPlaceholderString(value) {
					delete(args, key)
					clearClearedMediaPrefField(&pref, key)
					explicitPref[key] = true
					continue
				}
				args[key] = value
				syncMediaPrefFromArg(&pref, key, value)
				explicitPref[key] = true
			}
			continue
		}
		switch {
		case mode == "image" && key == "quality":
			pref.Quality, explicitPref["quality"] = stringValue(value), true
		case mode == "video" && key == "vquality":
			pref.Vquality, explicitPref["vquality"] = stringValue(value), true
		case mode == "audio" && key == "audioFormat":
			pref.AudioFormat, explicitPref["audioFormat"] = stringValue(value), true
		case mode == "audio" && key == "audioSpeed":
			pref.AudioSpeed, explicitPref["audioSpeed"] = stringValue(value), true
		}
	}
	if patchHasLogical && !patchHasChannel {
		delete(args, "channelId")
		delete(args, "modelKey")
		selection.ChannelID = ""
		selection.ModelKey = ""
	} else if patchHasChannel && !patchHasLogical {
		delete(args, "logicalModelId")
		selection.LogicalModelID = ""
	}

	// 检测模型切换：清空 patch 与 overrideSelection 未显式传入的旧模型扩展偏好。
	nextLogical, nextCh, nextModel := effectiveModelIdentity(selection, mode)
	if nextLogical != baseLogical || nextCh != baseCh || nextModel != baseModel {
		if !explicitPref["quality"] {
			pref.Quality = ""
		}
		if !explicitPref["vquality"] {
			pref.Vquality = ""
		}
		if !explicitPref["audioFormat"] {
			pref.AudioFormat = ""
		}
		if !explicitPref["audioSpeed"] {
			pref.AudioSpeed = ""
		}
		if !explicitPref["size"] {
			pref.Size = ""
			delete(args, "size")
		}
		if !explicitPref["seconds"] {
			pref.Seconds = 0
			delete(args, "seconds")
		}
		if !explicitPref["promptExtend"] {
			pref.PromptExtend = nil
			delete(args, "promptExtend")
		}
		if !explicitPref["outputFormat"] {
			pref.OutputFormat = ""
			delete(args, "outputFormat")
		}
		if !explicitPref["cameraFixed"] {
			pref.CameraFixed = nil
			delete(args, "cameraFixed")
		}
		if !explicitPref["returnLastFrame"] {
			pref.ReturnLastFrame = nil
			delete(args, "returnLastFrame")
		}
	}

	if mode != "" {
		if selection.Media == nil {
			selection.Media = map[string]agentdto.MediaPreference{}
		}
		selection.Media[mode] = pref
	}
	if _, ok := allowed["nodeId"]; ok {
		if _, exists := args["nodeId"]; !exists || strings.TrimSpace(stringValue(args["nodeId"])) == "" {
			args["nodeId"] = frozenNodeID
		}
	}
	for key := range args {
		if _, ok := allowed[key]; !ok {
			delete(args, key)
		}
	}
	return selection
}

func applySelectionPatchKey(key string, value any, args map[string]any, selection *agentdto.ModelSelection, pref *agentdto.MediaPreference) {
	cleared := value == nil || isEmptyPlaceholderString(value)
	if cleared {
		delete(args, key)
	} else {
		args[key] = value
		pref.LogicalModelID, pref.ChannelID, pref.ModelKey = "", "", ""
	}
	val := stringValue(value)
	switch key {
	case "logicalModelId":
		selection.LogicalModelID = val
		if cleared {
			pref.LogicalModelID = ""
		}
	case "channelId":
		selection.ChannelID = val
		if cleared {
			pref.ChannelID = ""
		}
	case "modelKey":
		selection.ModelKey = val
		if cleared {
			pref.ModelKey = ""
		}
	}
}

func applyLogicalModelSelection(selection *agentdto.ModelSelection, pref *agentdto.MediaPreference, allowed map[string]struct{}, args map[string]any, logicalID string) {
	selection.LogicalModelID, selection.ChannelID, selection.ModelKey = logicalID, "", ""
	if _, ok := allowed["logicalModelId"]; ok {
		args["logicalModelId"] = logicalID
	}
	delete(args, "channelId")
	delete(args, "modelKey")
	pref.LogicalModelID, pref.ChannelID, pref.ModelKey = "", "", ""
}

func applyChannelModelSelection(selection *agentdto.ModelSelection, pref *agentdto.MediaPreference, allowed map[string]struct{}, args map[string]any, channelID, modelKey string) {
	selection.LogicalModelID, selection.ChannelID, selection.ModelKey = "", channelID, modelKey
	delete(args, "logicalModelId")
	setOrDeleteAllowedArg(allowed, args, "channelId", channelID)
	setOrDeleteAllowedArg(allowed, args, "modelKey", modelKey)
	pref.LogicalModelID, pref.ChannelID, pref.ModelKey = "", "", ""
}

func setOrDeleteAllowedArg(allowed map[string]struct{}, args map[string]any, key, val string) {
	if val != "" {
		if _, ok := allowed[key]; ok {
			args[key] = val
		}
		return
	}
	delete(args, key)
}

func mergeModeMediaPreference(
	pref *agentdto.MediaPreference,
	selection *agentdto.ModelSelection,
	allowed map[string]struct{},
	args map[string]any,
	override agentdto.MediaPreference,
	hasTopModelOverride bool,
	explicit map[string]bool,
) {
	if !hasTopModelOverride {
		if logicalID := strings.TrimSpace(override.LogicalModelID); logicalID != "" {
			applyLogicalModelSelection(selection, pref, allowed, args, logicalID)
			pref.LogicalModelID = logicalID
		} else if chID, mKey := strings.TrimSpace(override.ChannelID), strings.TrimSpace(override.ModelKey); chID != "" || mKey != "" {
			applyChannelModelSelection(selection, pref, allowed, args, chID, mKey)
			pref.ChannelID = chID
			pref.ModelKey = mKey
		}
	}
	if size := strings.TrimSpace(override.Size); size != "" {
		pref.Size = size
		explicit["size"] = true
		if _, ok := allowed["size"]; ok {
			args["size"] = size
		}
	}
	if quality := strings.TrimSpace(override.Quality); quality != "" {
		pref.Quality = quality
		explicit["quality"] = true
	}
	if vquality := strings.TrimSpace(override.Vquality); vquality != "" {
		pref.Vquality = vquality
		explicit["vquality"] = true
	}
	if override.Seconds != 0 {
		pref.Seconds = override.Seconds
		explicit["seconds"] = true
		if _, ok := allowed["seconds"]; ok {
			args["seconds"] = override.Seconds
		}
	}
	if override.GenerateAudio != nil {
		val := *override.GenerateAudio
		pref.GenerateAudio = &val
		if _, ok := allowed["generateAudio"]; ok {
			args["generateAudio"] = val
		}
	}
	if override.PromptExtend != nil {
		val := *override.PromptExtend
		pref.PromptExtend = &val
		explicit["promptExtend"] = true
		if _, ok := allowed["promptExtend"]; ok {
			args["promptExtend"] = val
		}
	}
	if outputFormat := strings.TrimSpace(override.OutputFormat); outputFormat != "" {
		pref.OutputFormat = outputFormat
		explicit["outputFormat"] = true
		if _, ok := allowed["outputFormat"]; ok {
			args["outputFormat"] = outputFormat
		}
	}
	if override.CameraFixed != nil {
		val := *override.CameraFixed
		pref.CameraFixed = &val
		explicit["cameraFixed"] = true
		if _, ok := allowed["cameraFixed"]; ok {
			args["cameraFixed"] = val
		}
	}
	if override.ReturnLastFrame != nil {
		val := *override.ReturnLastFrame
		pref.ReturnLastFrame = &val
		explicit["returnLastFrame"] = true
		if _, ok := allowed["returnLastFrame"]; ok {
			args["returnLastFrame"] = val
		}
	}
	if voice := strings.TrimSpace(override.Voice); voice != "" {
		pref.Voice = voice
		if _, ok := allowed["voice"]; ok {
			args["voice"] = voice
		}
	}
	if instructions := strings.TrimSpace(override.Instructions); instructions != "" {
		pref.Instructions = instructions
		if _, ok := allowed["instructions"]; ok {
			args["instructions"] = instructions
		}
	}
	if audioFormat := strings.TrimSpace(override.AudioFormat); audioFormat != "" {
		pref.AudioFormat = audioFormat
		explicit["audioFormat"] = true
	}
	if audioSpeed := strings.TrimSpace(override.AudioSpeed); audioSpeed != "" {
		pref.AudioSpeed = audioSpeed
		explicit["audioSpeed"] = true
	}
}

func syncMediaPrefFromArg(pref *agentdto.MediaPreference, key string, value any) {
	switch key {
	case "size":
		pref.Size = stringValue(value)
	case "seconds":
		if n, ok := mediaArgsNumber(value); ok {
			pref.Seconds = int(n)
		}
	case "generateAudio":
		if b, ok := value.(bool); ok {
			pref.GenerateAudio = &b
		}
	case "promptExtend":
		if b, ok := value.(bool); ok {
			pref.PromptExtend = &b
		}
	case "outputFormat":
		pref.OutputFormat = stringValue(value)
	case "cameraFixed":
		if b, ok := value.(bool); ok {
			pref.CameraFixed = &b
		}
	case "returnLastFrame":
		if b, ok := value.(bool); ok {
			pref.ReturnLastFrame = &b
		}
	case "voice":
		pref.Voice = stringValue(value)
	case "instructions":
		pref.Instructions = stringValue(value)
	}
}

func clearClearedMediaPrefField(pref *agentdto.MediaPreference, key string) {
	switch key {
	case "size":
		pref.Size = ""
	case "seconds":
		pref.Seconds = 0
	case "generateAudio":
		pref.GenerateAudio = nil
	case "promptExtend":
		pref.PromptExtend = nil
	case "outputFormat":
		pref.OutputFormat = ""
	case "cameraFixed":
		pref.CameraFixed = nil
	case "returnLastFrame":
		pref.ReturnLastFrame = nil
	case "voice":
		pref.Voice = ""
	case "instructions":
		pref.Instructions = ""
	}
}
