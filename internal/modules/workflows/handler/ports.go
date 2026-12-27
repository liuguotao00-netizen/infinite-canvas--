package workflows

import (
	context "context"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	time "time"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext            func(ctx context.Context) (AuthUser, bool)
	ComfyBridgeUseCases        ComfyBridgeUseCases
	RunninghubWorkflowUseCases RunninghubWorkflowUseCases
	WorkflowUseCases           WorkflowUseCases
}

type ComfyBridgeUseCases struct {
	ListComfyBridges                func(scope string, ownerID string) ([]workflowssvc.ComfyBridgeSummary, error)
	RegisterComfyBridge             func(scope string, ownerID string, name string) (workflowssvc.ComfyBridgeRegistration, error)
	InspectComfyBridge              func(ctx context.Context, scope string, ownerID string, input workflowssvc.ComfyBridgeInspectInput) (workflowssvc.ComfyBridgeInspectResult, error)
	DeleteComfyBridge               func(ctx context.Context, scope string, ownerID string, id string) error
	HeartbeatComfyBridge            func(bridgeID string, capabilities map[string]any) error
	ConfirmComfyBridgeResultCleanup func(bridge workflowsapp.ComfyBridgeRef, requestID string, leaseToken string) (bool, error)
	PollComfyBridge                 func(ctx context.Context, bridge workflowsapp.ComfyBridgeRef, queue string) (*workflowssvc.ComfyBridgeJob, error)
	RenewComfyBridgeLease           func(bridgeID string, requestID string, leaseToken string, checkpoint map[string]any) (time.Time, bool, error)
	CompleteComfyBridge             func(ctx context.Context, bridge workflowsapp.ComfyBridgeRef, requestID string, leaseToken string, status string, result map[string]any, failure string, dispatchState ...string) (bool, error)
	AuthenticateComfyBridge         func(token string) (workflowsdto.ComfyBridge, error)
}

type RunninghubWorkflowUseCases struct {
	InspectRunningHub      func(ctx context.Context, input workflowssvc.RunningHubInspectInput) (workflowsapp.WorkflowEntry, error)
	InspectAdminRunningHub func(ctx context.Context, index *int, channel channelsdto.ChannelRuntime, input workflowssvc.RunningHubInspectInput) (workflowsapp.WorkflowEntry, error)
}

type WorkflowUseCases struct {
	ListPublicCreativeWorkflows      func(catalog string) ([]workflowssvc.CreativeWorkflowPayload, error)
	ListCreativeWorkflows            func(ctx context.Context, catalog string) ([]workflowssvc.CreativeWorkflowPayload, error)
	SaveCreativeWorkflow             func(ctx context.Context, payload workflowssvc.CreativeWorkflowPayload) (workflowssvc.CreativeWorkflowPayload, error)
	ForkCreativeWorkflow             func(ctx context.Context, id string) (workflowssvc.CreativeWorkflowPayload, error)
	SubmitCreativeWorkflow           func(ctx context.Context, id string) (workflowssvc.CreativeWorkflowPayload, error)
	DeleteCreativeWorkflow           func(ctx context.Context, id string) error
	DraftCreativeWorkflow            func(ctx context.Context, request workflowssvc.WorkflowAgentDraftRequest) (workflowssvc.WorkflowAgentDraftResponse, error)
	ListAgentDrafts                  func(ctx context.Context, page, pageSize int) (workflowssvc.WorkflowAgentDraftList, error)
	GetAgentDraft                    func(ctx context.Context, id string) (workflowssvc.WorkflowAgentDraftResponse, error)
	ListAdminCreativeWorkflows       func(catalog string) ([]workflowssvc.CreativeWorkflowPayload, error)
	SaveAdminCreativeWorkflow        func(ctx context.Context, payload workflowssvc.CreativeWorkflowPayload) (workflowssvc.CreativeWorkflowPayload, error)
	DeleteAdminCreativeWorkflow      func(id string) error
	ReviewCreativeWorkflowSubmission func(ctx context.Context, personalID string, request workflowssvc.WorkflowReviewRequest) (workflowssvc.CreativeWorkflowPayload, error)
}
