package bootstrap

import (
	userssvc "mfncanvas/internal/modules/users/service"

	context "context"

	gorm "gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"

	workflowshandler "mfncanvas/internal/modules/workflows/handler"

	workflowsapp "mfncanvas/internal/modules/workflows/application"
	workflowssvc "mfncanvas/internal/modules/workflows/service"

	time "time"
)

func bindWorkflowsHTTP(store *gorm.DB, workflowsApp workflowsapp.Service) workflowshandler.Endpoints {
	return workflowshandler.Endpoints{
		UserFromContext: func(ctx context.Context) (workflowshandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		ComfyBridgeUseCases: workflowshandler.ComfyBridgeUseCases{
			ListComfyBridges: func(scope string, ownerID string) ([]workflowssvc.ComfyBridgeSummary, error) {
				return workflowssvc.ListComfyBridges(store, scope, ownerID)
			},
			RegisterComfyBridge: func(scope string, ownerID string, name string) (workflowssvc.ComfyBridgeRegistration, error) {
				return workflowssvc.RegisterComfyBridge(store, scope, ownerID, name)
			},
			InspectComfyBridge: workflowsApp.InspectComfyBridge,
			DeleteComfyBridge: func(ctx context.Context, scope string, ownerID string, id string) error {
				return workflowsApp.DeleteComfyBridge(ctx, scope, ownerID, id)
			},
			HeartbeatComfyBridge: func(bridge workflowshandler.ComfyBridge, capabilities map[string]any) error {
				result0 := workflowssvc.HeartbeatComfyBridge(store, bridge.ID, capabilities)
				return result0
			},
			ConfirmComfyBridgeResultCleanup: func(bridge workflowshandler.ComfyBridge, requestID string, leaseToken string) (bool, error) {
				result0, result1 := workflowsApp.ConfirmComfyBridgeResultCleanup(workflowsapp.ComfyBridgeRef{ID: bridge.ID, OwnerScope: bridge.OwnerScope, OwnerID: bridge.OwnerID}, requestID, leaseToken)
				return result0, result1
			},
			PollComfyBridge: func(ctx context.Context, bridge workflowshandler.ComfyBridge, queue string) (*workflowssvc.ComfyBridgeJob, error) {
				result0, result1 := workflowsApp.PollComfyBridge(ctx, workflowsapp.ComfyBridgeRef{ID: bridge.ID, OwnerScope: bridge.OwnerScope, OwnerID: bridge.OwnerID}, queue)
				return result0, result1
			},
			RenewComfyBridgeLease: func(bridge workflowshandler.ComfyBridge, requestID string, leaseToken string, checkpoint map[string]any) (time.Time, bool, error) {
				result0, result1, result2 := workflowssvc.RenewComfyBridgeLease(store, bridge.ID, requestID, leaseToken, checkpoint)
				return result0, result1, result2
			},
			CompleteComfyBridge: func(ctx context.Context, bridge workflowshandler.ComfyBridge, requestID string, leaseToken string, status string, result map[string]any, failure string) (bool, error) {
				result0, result1 := workflowsApp.CompleteComfyBridge(ctx, workflowsapp.ComfyBridgeRef{ID: bridge.ID, OwnerScope: bridge.OwnerScope, OwnerID: bridge.OwnerID}, requestID, leaseToken, status, result, failure)
				return result0, result1
			},
			AuthenticateComfyBridge: func(token string) (workflowshandler.ComfyBridge, error) {
				result0, result1 := workflowssvc.AuthenticateComfyBridge(store, token)
				return workflowshandler.ComfyBridge(result0), result1
			},
		},
		RunninghubWorkflowUseCases: workflowshandler.RunninghubWorkflowUseCases{
			InspectRunningHub: func(ctx context.Context, input workflowssvc.RunningHubInspectInput) (workflowshandler.WorkflowEntry, error) {
				result0, result1 := workflowsApp.InspectRunningHub(ctx, input)
				return toWorkflowsEntryFromApp(result0), result1
			},
			InspectAdminRunningHub: func(ctx context.Context, index *int, channel workflowshandler.ModelChannel, input workflowssvc.RunningHubInspectInput) (workflowshandler.WorkflowEntry, error) {
				result0, result1 := workflowsApp.InspectAdminRunningHub(ctx, index, fromWorkflowsModelChannel(channel), input)
				return toWorkflowsEntryFromApp(result0), result1
			},
		},
		WorkflowUseCases: workflowshandler.WorkflowUseCases{
			ListPublicCreativeWorkflows: workflowsApp.ListPublicCreativeWorkflows,
			ListCreativeWorkflows:       workflowsApp.ListCreativeWorkflows,
			SaveCreativeWorkflow:        workflowsApp.SaveCreativeWorkflow,
			ForkCreativeWorkflow:        workflowsApp.ForkCreativeWorkflow,
			SubmitCreativeWorkflow:      workflowsApp.SubmitCreativeWorkflow,
			DeleteCreativeWorkflow:      workflowsApp.DeleteCreativeWorkflow,
			DraftCreativeWorkflow:       workflowsApp.DraftCreativeWorkflow,
			ListAgentDrafts:             workflowsApp.ListAgentDrafts,
			GetAgentDraft:               workflowsApp.GetAgentDraft,
			ListAdminCreativeWorkflows:  workflowsApp.ListAdminCreativeWorkflows,
			SaveAdminCreativeWorkflow: func(ctx context.Context, payload workflowssvc.CreativeWorkflowPayload) (workflowssvc.CreativeWorkflowPayload, error) {
				return workflowssvc.SaveAdminCreativeWorkflow(store, ctx, payload)
			},
			DeleteAdminCreativeWorkflow: func(id string) error { return workflowssvc.DeleteAdminCreativeWorkflow(store, id) },
			ReviewCreativeWorkflowSubmission: func(ctx context.Context, personalID string, request workflowssvc.WorkflowReviewRequest) (workflowssvc.CreativeWorkflowPayload, error) {
				return workflowssvc.ReviewCreativeWorkflowSubmission(store, ctx, personalID, request)
			},
		},
	}
}

func fromWorkflowsModelChannel(v workflowshandler.ModelChannel) channelsdto.ChannelRuntime {
	return channelsdto.ChannelRuntime{
		ID: v.ID, APIFormat: v.APIFormat, Name: v.Name, BaseURL: v.BaseURL, APIKey: v.APIKey,
		Models: v.Models, BridgeID: v.BridgeID, RetiredModels: v.RetiredModels,
		MediaTransport: v.MediaTransport, Timeout: v.Timeout, Enabled: v.Enabled, Remark: v.Remark,
	}
}

func toWorkflowsEntryFromApp(v workflowsapp.WorkflowEntry) workflowshandler.WorkflowEntry {
	return workflowshandler.WorkflowEntry{
		Provider: v.Provider, Kind: v.Kind, WorkflowID: v.WorkflowID, Title: v.Title,
		Capability: v.Capability, Enabled: v.Enabled, Fields: v.Fields,
		WorkflowJSON: v.WorkflowJSON, WorkflowGraph: v.WorkflowGraph,
	}
}
