package application

import (
	"context"
	"testing"

	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func TestBuildToolFailedPayloadEnforcesRequiredActionWhitelist(t *testing.T) {
	allowed := map[string]bool{
		agentdto.RequiredActionFixArguments: true,
		agentdto.RequiredActionRereadCanvas: true,
		agentdto.RequiredActionRetry:        true,
		agentdto.RequiredActionAskUser:      true,
		agentdto.RequiredActionReportToUser: true,
		agentdto.RequiredActionReview:       true,
	}

	cases := []struct {
		name       string
		rawAction  string
		errorClass string
		want       string
	}{
		{name: "非契约 reconcile_task 收敛到合法枚举", rawAction: "reconcile_task", errorClass: agentdto.ErrorClassUpstreamFailure, want: agentdto.RequiredActionReportToUser},
		{name: "非契约 repair_writeback_only 收敛到合法枚举", rawAction: "repair_writeback_only", errorClass: agentdto.ErrorClassUpstreamFailure, want: agentdto.RequiredActionReportToUser},
		{name: "deferred 专用 resend 收敛为 review", rawAction: agentdto.RequiredActionResend, errorClass: agentdto.ErrorClassStateConflict, want: agentdto.RequiredActionReview},
		{name: "空值按参数错误收敛为 fix_arguments", rawAction: "", errorClass: agentdto.ErrorClassInvalidArguments, want: agentdto.RequiredActionFixArguments},
		{name: "合法 review 原样保留", rawAction: agentdto.RequiredActionReview, errorClass: agentdto.ErrorClassUpstreamFailure, want: agentdto.RequiredActionReview},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := map[string]any{
				"ok":             false,
				"code":           "canvas_writeback_failed",
				"message":        "画布写回失败",
				"errorClass":     tc.errorClass,
				"requiredAction": tc.rawAction,
			}
			class := agentservice.ClassifyToolResult(result)
			if !allowed[class.RequiredAction] {
				t.Fatalf("ClassifyToolResult 返回了非法 requiredAction=%q", class.RequiredAction)
			}
			payload := buildToolFailedPayload("call-1", "edit_image", class, result, nil)
			if !allowed[payload.RequiredAction] {
				t.Fatalf("buildToolFailedPayload 返回了非法 requiredAction=%q", payload.RequiredAction)
			}
			if payload.RequiredAction != tc.want {
				t.Fatalf("期望 requiredAction=%q，实际=%q", tc.want, payload.RequiredAction)
			}
		})
	}
}

type stubMediaAssetPort struct {
	called   int
	lastReq  agentdto.MediaAssetRequest
	returnID string
	err      error
}

func (s *stubMediaAssetPort) EnsureGeneratedMediaAsset(_ context.Context, req agentdto.MediaAssetRequest) (string, error) {
	s.called++
	s.lastReq = req
	if s.err != nil {
		return "", s.err
	}
	return s.returnID, nil
}

type stubCanvasForReconcile struct {
	nodes      []map[string]any
	appliedOps [][]map[string]any
	revision   int64
}

func (s *stubCanvasForReconcile) GetProject(_ context.Context, _, projectID string) (agentdto.CanvasProjectSnapshot, error) {
	return agentdto.CanvasProjectSnapshot{ID: projectID, Revision: s.revision, Nodes: s.nodes}, nil
}

func (s *stubCanvasForReconcile) ApplyOperations(_ context.Context, _, _, _ string, _ int64, ops []map[string]any) (agentdto.CanvasApplyResult, error) {
	s.appliedOps = append(s.appliedOps, ops)
	s.revision++
	return agentdto.CanvasApplyResult{Revision: s.revision}, nil
}

func (s *stubCanvasForReconcile) ApplyOperationsWithSnapshot(ctx context.Context, userID, projectID, mutationID string, baseRevision int64, ops []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	res, err := s.ApplyOperations(ctx, userID, projectID, mutationID, baseRevision, ops)
	return agentdto.CanvasSemanticSnapshotResult{Revision: res.Revision, MutationID: res.MutationID}, err
}

func (s *stubCanvasForReconcile) UndoSemanticSnapshot(context.Context, string, string, string, string, string, func(any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, nil
}

func (s *stubCanvasForReconcile) RenameProject(context.Context, string, string, string) error {
	return nil
}

type stubMediaForReconcile struct {
	taskID string
	task   agentdto.MediaTaskResult
}

func (s *stubMediaForReconcile) QuoteMedia(context.Context, agentdto.MediaTaskRequest) (agentdto.MediaPrice, error) {
	return agentdto.MediaPrice{}, nil
}

func (s *stubMediaForReconcile) AgentMediaTaskID(context.Context, string, string, string, string) (string, error) {
	return s.taskID, nil
}

func (s *stubMediaForReconcile) CreateAndWaitTask(context.Context, agentdto.MediaTaskRequest, func(string)) (agentdto.MediaTaskResult, error) {
	return agentdto.MediaTaskResult{}, nil
}

func (s *stubMediaForReconcile) GetTask(context.Context, string, string) (agentdto.MediaTaskResult, error) {
	return s.task, nil
}

func TestReconcileMediaEnsuresAssetBeforeCanvasWriteback(t *testing.T) {
	canvasStub := &stubCanvasForReconcile{
		revision: 3,
		nodes: []map[string]any{{
			"id":    "img-node-1",
			"type":  "image",
			"title": "修图节点",
			"metadata": map[string]any{
				"status":       "loading",
				"clientTaskId": "attempt-1",
				"taskId":       "task-1",
			},
		}},
	}
	mediaStub := &stubMediaForReconcile{
		taskID: "task-1",
		task: agentdto.MediaTaskResult{
			TaskID: "task-1",
			Status: "succeeded",
			Result: map[string]any{
				"media": []any{map[string]any{
					"storageKey": "resource:res-1",
					"dataUrl":    "/api/resources/res-1/file",
					"mimeType":   "image/png",
					"bytes":      float64(1024),
					"width":      float64(512),
					"height":     float64(512),
				}},
			},
		},
	}
	assetStub := &stubMediaAssetPort{returnID: "ua-generated-1"}
	reg := tools.NewRegistry(canvasStub, nil, nil, mediaStub, nil, nil, nil).WithMediaAssets(assetStub)

	res, _, err := reg.ReconcileMedia(&tools.ExecContext{
		Ctx: context.Background(), UserID: "u-1", ProjectID: "p-1", RunID: "r-1", CallID: "c-1",
	}, "img-node-1", "attempt-1", "task-1")
	if err != nil {
		t.Fatalf("ReconcileMedia 返回错误: %v", err)
	}
	if res["ok"] != true {
		t.Fatalf("期望写回成功，实际: %#v", res)
	}
	if assetStub.called != 1 {
		t.Fatalf("期望调用 EnsureGeneratedMediaAsset 1 次，实际 %d 次", assetStub.called)
	}
	if assetStub.lastReq.StorageKey != "resource:res-1" || assetStub.lastReq.Kind != "image" || assetStub.lastReq.TaskID != "task-1" {
		t.Fatalf("素材登记参数不符: %#v", assetStub.lastReq)
	}
	if res["assetId"] != "ua-generated-1" {
		t.Fatalf("期望返回 assetId=ua-generated-1，实际=%v", res["assetId"])
	}
	if len(canvasStub.appliedOps) != 1 || len(canvasStub.appliedOps[0]) != 1 {
		t.Fatalf("期望写入 1 条画布 patch_node 操作，实际=%#v", canvasStub.appliedOps)
	}
	patch, _ := canvasStub.appliedOps[0][0]["patch"].(map[string]any)
	if patch["metadata.assetId"] != "ua-generated-1" {
		t.Fatalf("期望画布补丁携带 metadata.assetId=ua-generated-1，实际=%#v", patch)
	}
}
