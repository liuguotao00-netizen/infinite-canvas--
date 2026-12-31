package agentadapters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	agentapp "mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/toolcatalog"
	bridgeapp "mfncanvas/internal/modules/bridge/application"
	bridgedto "mfncanvas/internal/modules/bridge/dto"
	settingsapp "mfncanvas/internal/modules/settings/application"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

// LocalBridgeAdapter 将 bridge 模块能力正交适配为云端 Agent 的 LocalBridgePort（确保 bridge 与 agent 零互导）。
type LocalBridgeAdapter struct {
	Bridge *bridgeapp.Service
}

func (a LocalBridgeAdapter) requireBridge() (*bridgeapp.Service, error) {
	if a.Bridge == nil {
		return nil, errors.New("本地连接服务未初始化")
	}
	return a.Bridge, nil
}

// HasActiveDevices 判断站点开启本地连接且用户存在活跃已绑定设备。
func (a LocalBridgeAdapter) HasActiveDevices(ctx context.Context, userID string) (bool, error) {
	if a.Bridge == nil {
		return false, nil
	}
	return a.Bridge.HasActiveDevices(ctx, userID)
}

// ListDevices 列出用户已绑定的本地设备状态与能力概要。
func (a LocalBridgeAdapter) ListDevices(ctx context.Context, userID string) (any, error) {
	svc, err := a.requireBridge()
	if err != nil {
		return nil, err
	}
	return svc.ListDevices(ctx, userID)
}

// ListCapabilities 按可选 serverAlias 与 toolName 过滤读取目标设备能力与本机 MCP 目录。
func (a LocalBridgeAdapter) ListCapabilities(ctx context.Context, userID, deviceID, serverAlias, toolName string) (any, error) {
	svc, err := a.requireBridge()
	if err != nil {
		return nil, err
	}
	return svc.ListDeviceCapabilities(ctx, userID, deviceID, serverAlias, toolName)
}

// PreviewJob 生成本地设备操作的审批预览摘要与确定性 CallHash。
func (a LocalBridgeAdapter) PreviewJob(ctx context.Context, userID string, req agentdto.LocalBridgeJobInput) (agentdto.LocalBridgeJobPreview, error) {
	svc, err := a.requireBridge()
	if err != nil {
		return agentdto.LocalBridgeJobPreview{}, err
	}
	p, err := svc.PreviewJob(ctx, userID, toBridgeJobCreateRequest(req))
	if err != nil {
		return agentdto.LocalBridgeJobPreview{}, err
	}
	return agentdto.LocalBridgeJobPreview{
		Kind:        p.Kind,
		Title:       p.Title,
		Description: p.Description,
		CallHash:    p.CallHash,
		Items: []agentdto.LocalBridgePreviewItem{{
			Operation: p.Operation,
			Summary:   p.Summary,
			Details:   p.Details,
		}},
	}, nil
}

// SubmitJob 在事务外向本机设备派发已批准的受控任务。
func (a LocalBridgeAdapter) SubmitJob(ctx context.Context, userID string, req agentdto.LocalBridgeJobInput) (any, error) {
	svc, err := a.requireBridge()
	if err != nil {
		return nil, err
	}
	return svc.CreateJob(ctx, userID, toBridgeJobCreateRequest(req))
}

// GetJob 查询或长轮询等待本地任务进度与回执。
func (a LocalBridgeAdapter) GetJob(ctx context.Context, userID, jobID string, waitSec int) (any, error) {
	svc, err := a.requireBridge()
	if err != nil {
		return nil, err
	}
	if waitSec > 0 {
		return svc.WaitJob(ctx, userID, jobID, waitSec)
	}
	return svc.GetJob(ctx, userID, jobID)
}

// CancelJob 向本地设备任务发出取消意图。
func (a LocalBridgeAdapter) CancelJob(ctx context.Context, userID, jobID, reason string) (any, error) {
	svc, err := a.requireBridge()
	if err != nil {
		return nil, err
	}
	return svc.CancelJob(ctx, userID, jobID, reason)
}

func toBridgeJobCreateRequest(in agentdto.LocalBridgeJobInput) bridgedto.JobCreateRequest {
	argsRaw := json.RawMessage(`{}`)
	if len(in.Arguments) > 0 {
		if encoded, err := json.Marshal(in.Arguments); err == nil {
			argsRaw = encoded
		}
	}
	return bridgedto.JobCreateRequest{
		OperationID:      in.OperationID,
		DeviceID:         in.DeviceID,
		ProjectID:        in.ProjectID,
		CanvasID:         in.CanvasID,
		AgentRunID:       in.AgentRunID,
		Command:          in.Command,
		TimeoutSec:       in.TimeoutSec,
		Summary:          in.Summary,
		Arguments:        argsRaw,
		InputArtifactIDs: in.InputArtifactIDs,
		OutputFilename:   in.OutputFilename,
		PublicOrigin:     strings.TrimRight(strings.TrimSpace(config.Cfg.PublicBaseURL), "/"),
	}
}

// ExternalAgentToolAdapter 将 agent 模块的单源 external 平台工具目录、只读查询、写/收费提案与会话协作能力
// 正交适配为 bridge 模块的 ExternalAgentToolPort，实现 CLI 与 stdio MCP 的 100% 零能力退化。
type ExternalAgentToolAdapter struct {
	Agent    *agentapp.Service
	Settings settingsapp.Service
}

func (a ExternalAgentToolAdapter) requireAgent() (*agentapp.Service, error) {
	if a.Agent == nil {
		return nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "外部平台工具服务暂不可用")
	}
	return a.Agent, nil
}

// ListExternalTools 返回服务端 toolcatalog 中所有支持 external 环境且未被管理员禁用的工具 Schema。
func (a ExternalAgentToolAdapter) ListExternalTools(ctx context.Context) ([]bridgedto.ExternalToolDefinition, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if _, err := a.requireAgent(); err != nil {
		return nil, err
	}
	disabled := make(map[string]bool)
	if pol, err := a.Settings.AgentToolPolicy(); err == nil {
		for _, name := range pol.DisabledTools {
			disabled[name] = true
		}
	}
	defs := toolcatalog.All()
	out := make([]bridgedto.ExternalToolDefinition, 0, len(defs))
	for _, def := range defs {
		if disabled[def.Name] || !slices.Contains(def.Policy.Environments, "external") {
			continue
		}
		conds := make([]string, 0, len(def.Conditions))
		for _, c := range def.Conditions {
			conds = append(conds, string(c))
		}
		out = append(out, bridgedto.ExternalToolDefinition{
			Name:        def.Name,
			Description: def.Description,
			Domain:      def.Domain,
			Risk:        def.Risk,
			Conditions:  conds,
			Policy: bridgedto.ExternalToolPolicy{
				ReadOnly:      def.Policy.ReadOnly,
				Write:         def.Policy.Write,
				Billing:       def.Policy.Billing,
				AlwaysApprove: def.Policy.AlwaysApprove,
				Undoable:      def.Policy.Undoable,
				Prepare:       def.Policy.Prepare,
				Vision:        def.Policy.Vision,
				Scope:         def.Policy.Scope,
				Environments:  def.Policy.Environments,
			},
			InputSchema: def.InputSchema,
		})
	}
	return out, nil
}

// QueryPlatformTool 委托 agent.Service.QueryPlatformTool 执行只读或准备类平台工具。
func (a ExternalAgentToolAdapter) QueryPlatformTool(ctx context.Context, userID string, req bridgedto.ExternalToolQueryRequest) (json.RawMessage, error) {
	svc, err := a.requireAgent()
	if err != nil {
		return nil, err
	}
	res, err := svc.QueryPlatformTool(ctx, userID, agentdto.PlatformQuery{
		ProjectID:          req.ProjectID,
		ConversationID:     req.ConversationID,
		Execution:          req.Execution,
		CallID:             req.CallID,
		Name:               req.Name,
		Args:               req.Args,
		Selection:          toAgentModelSelection(req.Selection),
		SelectedNodeIDs:    req.SelectedNodeIDs,
		Budget:             req.Budget,
		MaxSteps:           req.MaxSteps,
		MaxGenerationTasks: req.MaxGenerationTasks,
		MaxVideoSeconds:    req.MaxVideoSeconds,
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

// StagePlatformCall 委托 agent.Service.StagePlatformCall 提交画布写入或收费生成审批提案。
func (a ExternalAgentToolAdapter) StagePlatformCall(ctx context.Context, userID string, req bridgedto.ExternalToolProposeRequest) (json.RawMessage, error) {
	svc, err := a.requireAgent()
	if err != nil {
		return nil, err
	}
	card, err := svc.StagePlatformCall(ctx, userID, agentdto.PlatformCall{
		ProjectID:            req.ProjectID,
		ConversationID:       req.ConversationID,
		Execution:            req.Execution,
		CallID:               req.CallID,
		Name:                 req.Name,
		Args:                 req.Args,
		Selection:            toAgentModelSelection(req.Selection),
		Budget:               req.Budget,
		MaxSteps:             req.MaxSteps,
		MaxGenerationTasks:   req.MaxGenerationTasks,
		MaxVideoSeconds:      req.MaxVideoSeconds,
		TrustedDirectChannel: true,
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(card)
}

// ConversationWork 委托 agent.Service.ConversationWork 读取或更新外部会话工作计划与表单。
func (a ExternalAgentToolAdapter) ConversationWork(ctx context.Context, userID string, req bridgedto.ExternalWorkRequest, op string) (json.RawMessage, error) {
	svc, err := a.requireAgent()
	if err != nil {
		return nil, err
	}
	steps := make([]agentdto.WorkStep, 0, len(req.Steps))
	for _, st := range req.Steps {
		steps = append(steps, agentdto.WorkStep{
			ID:      st.ID,
			Title:   st.Title,
			Depends: st.Depends,
			Inputs:  st.Inputs,
			Tool:    st.Tool,
			Stage:   st.Stage,
			Node:    st.Node,
		})
	}
	fields := make([]agentdto.WorkField, 0, len(req.Fields))
	for _, f := range req.Fields {
		fields = append(fields, agentdto.WorkField{
			ID:      f.ID,
			Label:   f.Label,
			Kind:    f.Kind,
			Options: f.Options,
			Min:     f.Min,
			Max:     f.Max,
		})
	}
	snap, err := svc.ConversationWork(ctx, userID, agentdto.WorkRequest{
		Project:       req.ProjectID,
		Conversation:  req.ConversationID,
		Version:       req.Version,
		AgentState:    req.AgentState,
		Steps:         steps,
		Fields:        fields,
		WaitingCallID: req.WaitingCallID,
		FormID:        req.FormID,
		FormVersion:   req.FormVersion,
		Answers:       req.Answers,
		Reject:        req.Reject,
		Reason:        req.Reason,
		StepID:        req.StepID,
		Runtime:       req.Runtime,
		Execution:     req.Execution,
		CallID:        req.CallID,
	}, op)
	if err != nil {
		return nil, err
	}
	return json.Marshal(snap)
}

func toAgentModelSelection(in bridgedto.ExternalModelSelection) agentdto.ModelSelection {
	out := agentdto.ModelSelection{
		LogicalModelID: in.LogicalModelID,
		ChannelID:      in.ChannelID,
		ModelKey:       in.ModelKey,
		TextModel:      in.TextModel,
	}
	if len(in.Media) > 0 {
		out.Media = make(map[string]agentdto.MediaPreference, len(in.Media))
		for k, v := range in.Media {
			out.Media[k] = agentdto.MediaPreference{
				LogicalModelID:  v.LogicalModelID,
				ChannelID:       v.ChannelID,
				ModelKey:        v.ModelKey,
				Quality:         v.Quality,
				Size:            v.Size,
				Vquality:        v.Vquality,
				Seconds:         v.Seconds,
				GenerateAudio:   v.GenerateAudio,
				PromptExtend:    v.PromptExtend,
				OutputFormat:    v.OutputFormat,
				CameraFixed:     v.CameraFixed,
				ReturnLastFrame: v.ReturnLastFrame,
				Voice:           v.Voice,
				AudioFormat:     v.AudioFormat,
				AudioSpeed:      v.AudioSpeed,
			}
		}
	}
	return out
}
