package application

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// routeSwitchCandidate 是一次候选备用线路切换的完整执行/账务入参。
type routeSwitchCandidate struct {
	routeID                string
	logicalModelRevisionID string
	channelID              string
	channelModelID         string
	channelName            string
	modelKey               string
	capability             string
	priceTierID            string
	inputJSON              string
	protocolBinding        string
	request                billingsvc.RouteSwitchRequest
}

// buildRouteSwitchCandidate 统一构造候选线路的能力准入、协议绑定、计费用量与账务请求：
//   - 排除 workflow 协议线路（runninghub/comfyui），避免把标准生成任务误切到工作流执行器；
//   - 视频任务重跑 ApplyVideoProcessingAdmission 复核目标渠道能力与处理参数；
//   - 免单任务（BillingOrderID == ""）跳过价格档与账单入参构造。
func (svc Service) buildRouteSwitchCandidate(store *gorm.DB, task *generationdto.Task, resolvedInput map[string]any, routed *channelsvc.RoutedModel) (*routeSwitchCandidate, error) {
	if task == nil || routed == nil {
		return nil, errors.New("缺少候选线路")
	}
	channelID := strings.TrimSpace(routed.ChannelModel.ChannelID)
	modelKey := strings.TrimSpace(routed.ChannelModel.ModelKey)
	channelModelID := strings.TrimSpace(routed.ChannelModel.ID)
	routeID := strings.TrimSpace(routed.Route.ID)
	if channelID == "" || modelKey == "" || channelModelID == "" || routeID == "" {
		return nil, errors.New("候选线路配置不完整")
	}
	protocolID := strings.TrimSpace(routed.ChannelModel.Protocol)
	if isWorkflowProviderProtocol(protocolID) {
		return nil, kernel.NewBusinessError(kernel.ReasonConflict, "候选线路为工作流协议，不支持切线")
	}
	if svc.deps.Channels.IsDeclarativeProtocol != nil && protocolID != "" {
		ok, err := svc.deps.Channels.IsDeclarativeProtocol(protocolID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, kernel.NewBusinessError(kernel.ReasonConflict, "候选线路协议不支持标准执行")
		}
	}
	capability := strings.TrimSpace(routed.ChannelModel.Capability)
	if strings.EqualFold(capability, "video") || task.Type == "canvas_video" || task.Type == "video" {
		profile, capErr := svc.resolveStoredChannelModelCapability(store, ChannelModelFromChannelsDTO(routed.ChannelModel))
		if capErr != nil {
			return nil, capErr
		}
		config, _ := generationsvc.TaskInputConfig(resolvedInput)
		if config == nil {
			config = map[string]any{}
			resolvedInput["config"] = config
		}
		if strings.TrimSpace(generationsvc.TaskConfigString(config, "interfaceType")) == "" && protocolID != "" {
			config["interfaceType"] = protocolID
		}
		if err := channelsvc.ApplyVideoProcessingAdmission(resolvedInput, config, profile, channelsvc.VideoProcessingAdmissionExecute); err != nil {
			return nil, err
		}
	}
	if err := svc.ValidateTaskCapability(store, resolvedInput); err != nil {
		return nil, err
	}
	binding, err := svc.captureTaskProtocolBinding(store, resolvedInput, nil)
	if err != nil {
		return nil, err
	}
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	exec.ChannelID = channelID
	exec.ChannelModelID = channelModelID
	exec.ModelKey = modelKey
	exec.Protocol = protocolID
	channelName := strings.TrimSpace(routed.ChannelModel.ChannelLabel)
	if channelName != "" {
		exec.ChannelName = channelName
	}
	encodedInput, err := generationsvc.WithTaskExecEnvelope(resolvedInput, exec)
	if err != nil {
		return nil, err
	}
	candidate := &routeSwitchCandidate{
		routeID:                routeID,
		logicalModelRevisionID: strings.TrimSpace(routed.Revision.ID),
		channelID:              channelID,
		channelModelID:         channelModelID,
		channelName:            channelName,
		modelKey:               modelKey,
		capability:             capability,
		inputJSON:              encodedInput,
		protocolBinding:        binding,
	}
	if strings.TrimSpace(task.BillingOrderID) == "" {
		return candidate, nil
	}
	decision := channelsvc.ChannelSelectionDecisionFromInput(resolvedInput, routed)
	priceTierID := strings.TrimSpace(decision.PriceTierID)
	if priceTierID == "" {
		return nil, billingsvc.ErrModelPriceNotConfigured
	}
	billInput := generationsvc.GenerationInputForBilling(resolvedInput)
	refUsage := referenceVideoUsageFromTaskInput(resolvedInput, billInput)
	refVideoBillingEnabled := routed.ChannelModel.ReferenceVideoBilling || (strings.EqualFold(routed.LogicalModel.PricePolicy, "unified") && routed.LogicalModel.ReferenceVideoBilling)
	if strings.EqualFold(capability, "video") && refVideoBillingEnabled && refUsage.Count > 0 {
		// 目标备线开启参考视频计费时，强制校验权威参考视频时长并禁止无时长（0 秒）漏计费切入。
		if err := resolveAuthoritativeReferenceVideos(store, task.UserID, resolvedInput, true); err != nil {
			return nil, err
		}
		billInput = generationsvc.GenerationInputForBilling(resolvedInput)
		refUsage = referenceVideoUsageFromTaskInput(resolvedInput, billInput)
		if refUsage.Seconds <= 0 {
			return nil, kernel.BadRequest("候选线路开启参考视频计费，但缺少有效参考视频时长")
		}
	}
	usage := billingsvc.DeriveBillingUsage(capability, billInput, generationsvc.CountBillingImageInputs(resolvedInput), refUsage.Count, refUsage.Seconds, priceTierID)
	if strings.EqualFold(capability, "video") && usage.BusinessQuantity <= 0 {
		return nil, errors.New("候选线路缺少视频计费时长")
	}
	candidate.priceTierID = priceTierID
	candidate.request = billingsvc.RouteSwitchRequest{
		OrderID: task.BillingOrderID, TaskID: task.ID, UserID: task.UserID, Capability: capability,
		LogicalModelID: task.LogicalModelID, PricePolicy: routed.LogicalModel.PricePolicy,
		ChannelID: channelID, ModelKey: modelKey, PriceTierID: priceTierID,
		Quantity: usage.Quantity, BusinessQuantity: usage.BusinessQuantity,
		Context: usage.Context, ImageInputs: usage.ImageInputs, ImageOutputs: usage.ImageOutputs,
		ReferenceVideoCount: usage.ReferenceVideoCount, ReferenceVideoSeconds: usage.ReferenceVideoSeconds,
	}
	return candidate, nil
}

// validateRouteSwitchTurnBudget 在切线事务内复核本轮授权范围、有效期、剩余积分、任务数与视频秒数。
// 任一项失效都返回显式业务错误，禁止在旧授权失效后继续补差或切线。
func (svc Service) validateRouteSwitchTurnBudget(tx *gorm.DB, task *generationdto.Task, reserveDelta int64) error {
	if task == nil {
		return errors.New("缺少任务")
	}
	if strings.TrimSpace(task.AgentTurnID) == "" {
		return nil
	}
	if svc.deps.Agent.TurnBudgetLimits == nil {
		return nil
	}
	limits, found, err := svc.deps.Agent.TurnBudgetLimits(tx, task.UserID, task.AgentTurnID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	now := time.Now().UTC()
	if !limits.ExpiresAt.IsZero() && !now.Before(limits.ExpiresAt) {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮轮次预算已过期，无法切换备用线路")
	}
	if limits.MaxGenerationTasks > 0 || limits.MaxVideoSeconds > 0 {
		usedTasks, usedSeconds, usageErr := svc.turnMediaUsageTx(tx, task.UserID, task.AgentTurnID)
		if usageErr != nil {
			return usageErr
		}
		if limits.MaxGenerationTasks > 0 && usedTasks > limits.MaxGenerationTasks {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮最多提交的生成任务数已超出授权上限")
		}
		if limits.MaxVideoSeconds > 0 && usedSeconds > limits.MaxVideoSeconds {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮视频生成累计秒数已超出授权上限")
		}
	}
	if reserveDelta > 0 && limits.MaxCreditsMicrocredits > 0 {
		if svc.deps.Billing.HeldCreditsForAgentTurn == nil {
			return errors.New("轮次积分占用统计能力未配置")
		}
		held, heldErr := svc.deps.Billing.HeldCreditsForAgentTurn(tx, task.UserID, task.AgentTurnID)
		if heldErr != nil {
			return heldErr
		}
		if held+reserveDelta > limits.MaxCreditsMicrocredits {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮 Agent 积分预算不足，无法切换备用线路")
		}
	}
	return nil
}

func (svc Service) turnMediaUsageTx(tx *gorm.DB, userID, agentTurnID string) (int, int, error) {
	if tx == nil {
		return 0, 0, errors.New("缺少事务")
	}
	return generationrepository.NewStore(tx).TurnMediaUsage(userID, agentTurnID)
}

func routeSwitchOriginalEnvelope(task *generationdto.Task) generationsvc.TaskExecEnvelope {
	if task == nil {
		return generationsvc.TaskExecEnvelope{}
	}
	input := generationsvc.ParseTaskInputMap(task.InputJSON)
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	if strings.TrimSpace(exec.ChannelID) == "" {
		if config, ok := input["config"].(map[string]any); ok {
			exec.ChannelID = strings.TrimSpace(generationsvc.TaskConfigString(config, "channelId"))
		}
	}
	if strings.TrimSpace(exec.ModelKey) == "" {
		if config, ok := input["config"].(map[string]any); ok {
			exec.ModelKey = strings.TrimPrefix(strings.TrimSpace(generationsvc.TaskConfigString(config, "model")), "models/")
		}
	}
	return exec
}
