package bootstrap

import (
	"context"
	"time"

	gorm "gorm.io/gorm"

	userssvc "mfncanvas/internal/modules/users/service"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	workflowshandler "mfncanvas/internal/modules/workflows/handler"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
)

func bindWorkflowsHTTP(store *gorm.DB, workflowsApp workflowsapp.Service) workflowshandler.Endpoints {
	return workflowshandler.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		ComfyBridgeUseCases: workflowshandler.ComfyBridgeUseCases{
			ListComfyBridges: func(scope string, ownerID string) ([]workflowssvc.ComfyBridgeSummary, error) {
				return workflowssvc.ListComfyBridges(store, scope, ownerID)
			},
			RegisterComfyBridge: func(scope string, ownerID string, name string) (workflowssvc.ComfyBridgeRegistration, error) {
				return workflowssvc.RegisterComfyBridge(store, scope, ownerID, name)
			},
			InspectComfyBridge: workflowsApp.InspectComfyBridge,
			DeleteComfyBridge:  workflowsApp.DeleteComfyBridge,
			HeartbeatComfyBridge: func(bridgeID string, capabilities map[string]any) error {
				return workflowssvc.HeartbeatComfyBridge(store, bridgeID, capabilities)
			},
			ConfirmComfyBridgeResultCleanup: workflowsApp.ConfirmComfyBridgeResultCleanup,
			PollComfyBridge:                 workflowsApp.PollComfyBridge,
			RenewComfyBridgeLease: func(bridgeID string, requestID string, leaseToken string, checkpoint map[string]any) (time.Time, bool, error) {
				return workflowssvc.RenewComfyBridgeLease(store, bridgeID, requestID, leaseToken, checkpoint)
			},
			CompleteComfyBridge: workflowsApp.CompleteComfyBridge,
			AuthenticateComfyBridge: func(token string) (workflowsdto.ComfyBridge, error) {
				return workflowssvc.AuthenticateComfyBridge(store, token)
			},
		},
		RunninghubWorkflowUseCases: workflowshandler.RunninghubWorkflowUseCases{
			InspectRunningHub:      workflowsApp.InspectRunningHub,
			InspectAdminRunningHub: workflowsApp.InspectAdminRunningHub,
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
