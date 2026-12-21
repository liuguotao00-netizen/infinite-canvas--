package workflows

import (
	context "context"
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
	HeartbeatComfyBridge            func(bridge ComfyBridge, capabilities map[string]any) error
	ConfirmComfyBridgeResultCleanup func(bridge ComfyBridge, requestID string, leaseToken string) (bool, error)
	PollComfyBridge                 func(ctx context.Context, bridge ComfyBridge, queue string) (*workflowssvc.ComfyBridgeJob, error)
	RenewComfyBridgeLease           func(bridge ComfyBridge, requestID string, leaseToken string, checkpoint map[string]any) (time.Time, bool, error)
	CompleteComfyBridge             func(ctx context.Context, bridge ComfyBridge, requestID string, leaseToken string, status string, result map[string]any, failure string) (bool, error)
	AuthenticateComfyBridge         func(token string) (ComfyBridge, error)
}

type RunninghubWorkflowUseCases struct {
	InspectRunningHub      func(ctx context.Context, input workflowssvc.RunningHubInspectInput) (WorkflowEntry, error)
	InspectAdminRunningHub func(ctx context.Context, index *int, channel ModelChannel, input workflowssvc.RunningHubInspectInput) (WorkflowEntry, error)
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
