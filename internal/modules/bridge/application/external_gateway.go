package application

import (
	"context"
	"encoding/json"
	"strings"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	"mfncanvas/internal/platform/kernel"
)

// ExternalToolGateway 是不可变的外部平台工具与 Remote MCP 网关。
// 由 bootstrap 在构造 agentService 之后一次性注入 core *Service 与 port bridgedto.ExternalAgentToolPort，
// 彻底消除运行期延迟 Setter，维持 bootstrap 严格单向无环构造顺序。
type ExternalToolGateway struct {
	core *Service
	port bridgedto.ExternalAgentToolPort
}

// NewExternalToolGateway 构造不可变的外部平台工具网关。
// port 允许为 nil（代表未装配 Agent 时的降级态：Remote MCP 内置画布/模型工具照常工作，外部平台工具返回 503 unavailable）。
func NewExternalToolGateway(core *Service, port bridgedto.ExternalAgentToolPort) *ExternalToolGateway {
	return &ExternalToolGateway{
		core: core,
		port: port,
	}
}

func (g *ExternalToolGateway) requireCore() (*Service, error) {
	if g == nil || g.core == nil {
		return nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "本地连接核心服务未初始化")
	}
	return g.core, nil
}

func (g *ExternalToolGateway) requireExternalToolPort() (bridgedto.ExternalAgentToolPort, error) {
	if g == nil || g.port == nil {
		return nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "外部平台工具服务暂不可用")
	}
	return g.port, nil
}

// DeviceListExternalTools 返回服务端 toolcatalog 中所有支持 external 环境且未被禁用的单源平台工具定义。
func (g *ExternalToolGateway) DeviceListExternalTools(ctx context.Context, dev bridgedto.AuthenticatedDevice) (bridgedto.ExternalToolListResponse, error) {
	core, err := g.requireCore()
	if err != nil {
		return bridgedto.ExternalToolListResponse{}, err
	}
	if err := core.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.ExternalToolListResponse{}, err
	}
	port, err := g.requireExternalToolPort()
	if err != nil {
		return bridgedto.ExternalToolListResponse{}, err
	}
	tools, err := port.ListExternalTools(ctx)
	if err != nil {
		return bridgedto.ExternalToolListResponse{}, err
	}
	return bridgedto.ExternalToolListResponse{Tools: tools, Total: len(tools)}, nil
}

// DeviceQueryExternalTool 委托 ExternalAgentToolPort 执行只读/准备类平台工具查询。
func (g *ExternalToolGateway) DeviceQueryExternalTool(ctx context.Context, dev bridgedto.AuthenticatedDevice, req bridgedto.ExternalToolQueryRequest) (json.RawMessage, error) {
	core, err := g.requireCore()
	if err != nil {
		return nil, err
	}
	if err := core.requireActiveDevice(ctx, dev); err != nil {
		return nil, err
	}
	port, err := g.requireExternalToolPort()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		req.ProjectID = strings.TrimSpace(req.CanvasID)
	}
	if strings.TrimSpace(req.ConversationID) == "" {
		req.ConversationID = "bridge-device:" + dev.ID
	}
	if strings.TrimSpace(req.Execution) == "" {
		req.Execution = "bridge-v1"
	}
	if strings.TrimSpace(req.CallID) == "" {
		req.CallID = bridgesvc.NewPrefixedID("bcall_")
	}
	if req.Args == nil {
		req.Args = map[string]any{}
	}
	return port.QueryPlatformTool(ctx, dev.UserID, req)
}

// DeviceProposeExternalTool 委托 ExternalAgentToolPort 提交画布写入或受会话权限保护的收费生成提案。
func (g *ExternalToolGateway) DeviceProposeExternalTool(ctx context.Context, dev bridgedto.AuthenticatedDevice, req bridgedto.ExternalToolProposeRequest) (json.RawMessage, error) {
	core, err := g.requireCore()
	if err != nil {
		return nil, err
	}
	if err := core.requireActiveDevice(ctx, dev); err != nil {
		return nil, err
	}
	if err := core.checkWritable(ctx); err != nil {
		return nil, err
	}
	port, err := g.requireExternalToolPort()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		req.ProjectID = strings.TrimSpace(req.CanvasID)
	}
	if strings.TrimSpace(req.ConversationID) == "" {
		req.ConversationID = "bridge-device:" + dev.ID
	}
	if strings.TrimSpace(req.Execution) == "" {
		req.Execution = "bridge-v1"
	}
	if strings.TrimSpace(req.CallID) == "" {
		req.CallID = bridgesvc.NewPrefixedID("bprop_")
	}
	if req.Args == nil {
		req.Args = map[string]any{}
	}
	return port.StagePlatformCall(ctx, dev.UserID, req)
}

// DeviceConversationWork 委托 ExternalAgentToolPort 读取或推进外部会话计划与协作表单状态。
func (g *ExternalToolGateway) DeviceConversationWork(ctx context.Context, dev bridgedto.AuthenticatedDevice, req bridgedto.ExternalWorkRequest, defaultOp string) (json.RawMessage, error) {
	core, err := g.requireCore()
	if err != nil {
		return nil, err
	}
	if err := core.requireActiveDevice(ctx, dev); err != nil {
		return nil, err
	}
	port, err := g.requireExternalToolPort()
	if err != nil {
		return nil, err
	}
	op := strings.ToLower(strings.TrimSpace(req.Operation))
	if op == "" {
		op = defaultOp
	}
	if op != "read" {
		if err := core.checkWritable(ctx); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		req.ProjectID = strings.TrimSpace(req.CanvasID)
	}
	if strings.TrimSpace(req.ConversationID) == "" {
		req.ConversationID = "bridge-device:" + dev.ID
	}
	if strings.TrimSpace(req.Runtime) == "" {
		req.Runtime = "external"
	}
	if strings.TrimSpace(req.Execution) == "" {
		req.Execution = "bridge-v1"
	}
	return port.ConversationWork(ctx, dev.UserID, req, op)
}
