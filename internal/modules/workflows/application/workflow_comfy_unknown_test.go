package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/modules/workflows"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func prepareInterruptedComfyBridgeJob(t *testing.T, svc Service, store *gorm.DB, bridge workflowsdto.ComfyBridge, taskID string) (workflowsmodel.ComfyBridgeRequest, *workflowssvc.ComfyBridgeJob) {
	t.Helper()
	if err := store.Table("tasks").Where("id = ?", taskID).
		Updates(map[string]any{
			"provider":                taskstate.WorkflowProviderComfyUI,
			"provider_dispatch_state": taskstate.DispatchSending,
			"provider_submit_key":     taskID,
		}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueComfyBridge(store, "personal", "owner-1", bridge.ID, taskID, "image", map[string]any{"mode": "image"}); err != nil {
		t.Fatal(err)
	}
	job, err := svc.PollComfyBridge(context.Background(), comfyBridgeRef(bridge), "execute")
	if err != nil || job == nil {
		t.Fatalf("poll job=%v err=%v", job, err)
	}
	if _, accepted, err := workflowssvc.RenewComfyBridgeLease(store, bridge.ID, job.ID, job.LeaseToken, map[string]any{"state": "submitting"}); err != nil || !accepted {
		t.Fatalf("renew checkpoint accepted=%v err=%v", accepted, err)
	}
	request, found, err := workflowsrepository.NewStore(store).GetComfyBridgeRequestByTaskID(taskID)
	if err != nil || !found {
		t.Fatalf("request found=%v err=%v", found, err)
	}
	return request, job
}

// P0-6 缺口：Comfy Bridge 提交中断且无法确认 PromptID 时必须收敛为 failed + dispatch=unknown，
// 任务证据 unknown、账单待核对（uncertain），绝不按确认失败自动退款。
func TestCompleteComfyBridgeInterruptedSubmissionGoesToReview(t *testing.T) {
	_, db, bridge, _ := newComfyBridgeFixture(t)
	captured := &[]capturedOutcome{}
	svc := New(db, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	createWorkflowTask(t, db, "wf-comfy-interrupted", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	request, job := prepareInterruptedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-interrupted")
	failure := "Bridge 在提交 ComfyUI 任务期间中断，无法确认 ComfyUI 是否已受理；未自动重发，费用待核对"

	ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, failure, taskstate.DispatchUnknown)
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-interrupted")
	if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("task=%+v, want failed + dispatch unknown", stored)
	}
	if !strings.Contains(stored.SettlementEvidenceJSON, `"submissionOutcome":"unknown"`) {
		t.Fatalf("evidence=%s, want unknown submissionOutcome", stored.SettlementEvidenceJSON)
	}
	if len(*captured) != 1 {
		t.Fatalf("outcomes=%d, want 1", len(*captured))
	}
	outcome := (*captured)[0].outcome
	if outcome.Status != "failed" || !outcome.Review || outcome.Evidence.SubmissionOutcome != "unknown" || outcome.Evidence.ProviderSubmitted || outcome.Evidence.UpstreamFailed {
		t.Fatalf("outcome=%+v, want failed review with unknown submission", outcome)
	}
	// 请求检查点持久化未知标记，后续用户查询/管理员查单与恢复不会误判为确认失败。
	reloaded, _ := workflowsrepository.NewStore(db).GetComfyBridgeRequest(request.ID)
	if !workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(reloaded.CheckpointJSON) {
		t.Fatalf("checkpoint=%s, want dispatch unknown", reloaded.CheckpointJSON)
	}

	// 重放同结果幂等；同状态但缺少 unknown 标记的冲突回调不得覆盖。
	replay, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, failure, taskstate.DispatchUnknown)
	if err != nil || !replay {
		t.Fatalf("idempotent replay ok=%v err=%v", replay, err)
	}
	if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, failure, "rejected"); err == nil {
		t.Fatal("conflicting dispatch replay must be rejected")
	}
	if len(*captured) != 1 {
		t.Fatalf("replay must not finalize twice: %d", len(*captured))
	}
}

// 兼容旧 Bridge 只回传 failed：请求检查点停在 submitting 且无 prompt_id 时仍按结果未知处理，
// 不依赖显式 dispatch 字段；显式 dispatch=rejected 才走确认未受理退款路径。
func TestCompleteComfyBridgeCheckpointSubmittingWithoutDispatchMarkerGoesToReview(t *testing.T) {
	_, db, bridge, _ := newComfyBridgeFixture(t)
	captured := &[]capturedOutcome{}
	svc := New(db, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	createWorkflowTask(t, db, "wf-comfy-legacy-unknown", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	_, job := prepareInterruptedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-legacy-unknown")
	ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, "Bridge 在提交期间中断")
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-legacy-unknown")
	if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("task=%+v, want failed + dispatch unknown", stored)
	}
	if len(*captured) != 1 || !(*captured)[0].outcome.Review || (*captured)[0].outcome.Evidence.SubmissionOutcome != "unknown" {
		t.Fatalf("outcomes=%+v, want unknown review", *captured)
	}
}

func TestCompleteComfyBridgeConfirmedRejectionStillRefunds(t *testing.T) {
	_, db, bridge, _ := newComfyBridgeFixture(t)
	captured := &[]capturedOutcome{}
	svc := New(db, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	createWorkflowTask(t, db, "wf-comfy-rejected", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	_, job := prepareInterruptedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-rejected")
	ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, "ComfyUI 拒绝提交", "rejected")
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-rejected")
	if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchPending {
		t.Fatalf("task=%+v, want failed + dispatch pending", stored)
	}
	if len(*captured) != 1 || (*captured)[0].outcome.Review || (*captured)[0].outcome.Evidence.SubmissionOutcome != "not_submitted" {
		t.Fatalf("outcomes=%+v, want confirmed rejection refund path", *captured)
	}
}

// 查询确认结果后按 succeeded 收敛：任务完成、证据 accepted，不进入待核对。
func TestCompleteComfyBridgeConfirmedResultConverges(t *testing.T) {
	_, db, bridge, _ := newComfyBridgeFixture(t)
	captured := &[]capturedOutcome{}
	svc := New(db, Deps{
		Poller: workflows.NewPoller(),
		StoreTaskResultMedia: func(context.Context, *gorm.DB, generationsvc.WorkflowTaskRecord, string, []byte, generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
			return generationsvc.StoredResultRef{Url: "https://cdn.example/stored.png"}, nil
		},
		GetBillingOrder: func(_ *gorm.DB, orderID string) (*BillingOrder, error) {
			return &BillingOrder{ID: orderID, BillingMode: "fixed_request", Capability: "image", Quantity: 1, Status: "running"}, nil
		},
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	createWorkflowTask(t, db, "wf-comfy-confirmed", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	_, job := prepareInterruptedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-confirmed")

	ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "succeeded",
		map[string]any{"media": []any{map[string]any{"mediaType": "image", "url": "https://cdn.example/confirmed.png"}}}, "", "")
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-confirmed")
	if stored == nil || stored.Status != taskstate.TaskStatusSucceeded || len(workflowURLsFromResultJSON(stored.ResultJSON)) != 1 {
		t.Fatalf("task=%+v, want succeeded with media", stored)
	}
	if len(*captured) != 1 || (*captured)[0].outcome.Status != "succeeded" || (*captured)[0].outcome.Review {
		t.Fatalf("outcome=%+v, want succeeded", *captured)
	}
}

// 用户/后台查询在 Bridge 请求已标记 unknown 时不得按确认失败退款；查询确认 succeeded 后正常返回终态成功。
func TestQueryAndRefreshComfyBridgeUnknownSubmission(t *testing.T) {
	_, db, bridge, _ := newComfyBridgeFixture(t)
	captured := &[]capturedOutcome{}
	svc := New(db, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	createWorkflowTask(t, db, "wf-comfy-query-unknown", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	request, job := prepareInterruptedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-query-unknown")
	// 模拟回调已把请求记为 failed+unknown，但任务终态尚未落库（例如回调后进程中断）。
	if ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, "Bridge 提交中断，结果未知", taskstate.DispatchUnknown); err != nil || !ok {
		t.Fatalf("seed failed+unknown request ok=%v err=%v", ok, err)
	}
	// 重置任务为活动状态以验证查询/刷新分类（真实场景为请求已持久化但任务终态写入前中断）。
	if err := db.Table("tasks").Where("id = ?", "wf-comfy-query-unknown").Updates(map[string]any{
		"status": taskstate.TaskStatusQueued, "error": "", "provider_dispatch_state": taskstate.DispatchSending,
	}).Error; err != nil {
		t.Fatal(err)
	}
	*captured = (*captured)[:0]

	query, err := svc.QueryBillingTask(context.Background(), queryRequestForWorkflow("wf-comfy-query-unknown", "u1"))
	if err != nil {
		t.Fatal(err)
	}
	if query.Kind != "terminal" || query.Status != string(taskstate.TaskStatusFailed) {
		t.Fatalf("query=%+v", query)
	}
	if query.Evidence.SubmissionOutcome != "unknown" || query.Evidence.UpstreamFailed || query.Evidence.ProviderSubmitted {
		t.Fatalf("unknown query evidence=%+v, must not look like confirmed failed", query.Evidence)
	}

	// 查询确认结果后（Bridge 请求已落库 succeeded）返回终态成功证据，不把未知提交误判为失败退款。
	if err := db.Model(&workflowsmodel.ComfyBridgeRequest{}).Where("id = ?", request.ID).Updates(map[string]any{
		"status": "succeeded", "result_json": `{"media":[{"mediaType":"image","url":"https://cdn.example/query.png"}]}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	confirmed, err := svc.QueryBillingTask(context.Background(), queryRequestForWorkflow("wf-comfy-query-unknown", "u1"))
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Kind != "terminal" || confirmed.Status != string(taskstate.TaskStatusSucceeded) || !confirmed.Evidence.UpstreamSucceeded {
		t.Fatalf("confirmed query=%+v", confirmed)
	}

	// 恢复 Bridge 请求为 failed+unknown，验证用户轮询刷新必须按 unknown 收敛为待核对。
	if err := db.Model(&workflowsmodel.ComfyBridgeRequest{}).Where("id = ?", request.ID).Updates(map[string]any{
		"status": "failed", "result_json": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetWorkflowTask(db, context.Background(), Actor{ID: "u1"}, "wf-comfy-query-unknown"); err != nil {
		t.Fatal(err)
	}
	if len(*captured) != 1 || !(*captured)[0].outcome.Review || (*captured)[0].outcome.Evidence.SubmissionOutcome != "unknown" {
		t.Fatalf("refresh outcomes=%+v, want one unknown review outcome", *captured)
	}
	stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-query-unknown")
	if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("refreshed task=%+v", stored)
	}
}

func queryRequestForWorkflow(taskID, userID string) generationsvc.TaskQueryRequest {
	return generationsvc.TaskQueryRequest{TaskID: taskID, UserID: userID, ExecutionKind: generationdto.ExecutionKindWorkflow}
}

// prepareSubmittedComfyBridgeJob 模拟 Comfy Bridge 已向 ComfyUI 提交并拿到 prompt_id 的执行中请求。
func prepareSubmittedComfyBridgeJob(t *testing.T, svc Service, store *gorm.DB, bridge workflowsdto.ComfyBridge, taskID string) (workflowsmodel.ComfyBridgeRequest, *workflowssvc.ComfyBridgeJob) {
	t.Helper()
	if err := store.Table("tasks").Where("id = ?", taskID).
		Updates(map[string]any{
			"provider":                taskstate.WorkflowProviderComfyUI,
			"provider_dispatch_state": taskstate.DispatchSending,
			"provider_submit_key":     taskID,
		}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueComfyBridge(store, "personal", "owner-1", bridge.ID, taskID, "image", map[string]any{"mode": "image"}); err != nil {
		t.Fatal(err)
	}
	job, err := svc.PollComfyBridge(context.Background(), comfyBridgeRef(bridge), "execute")
	if err != nil || job == nil {
		t.Fatalf("poll job=%v err=%v", job, err)
	}
	if _, accepted, err := workflowssvc.RenewComfyBridgeLease(store, bridge.ID, job.ID, job.LeaseToken, map[string]any{
		"state":    "submitted",
		"promptId": "prompt-" + taskID,
	}); err != nil || !accepted {
		t.Fatalf("renew submitted checkpoint accepted=%v err=%v", accepted, err)
	}
	request, found, err := workflowsrepository.NewStore(store).GetComfyBridgeRequestByTaskID(taskID)
	if err != nil || !found {
		t.Fatalf("request found=%v err=%v", found, err)
	}
	return request, job
}

// TestCompleteComfyBridgeFourStateContract 验证 Comfy Bridge 全部 4 种失败契约态
// （rejected / upstream_failed / result_persistence_failed / unknown）在回调入口、
// 幂等重放、QueryBillingTask 与 GetWorkflowTask 刷新中的一致语义，且未知非法态被 400 拒绝。
func TestCompleteComfyBridgeFourStateContract(t *testing.T) {
	t.Run("upstream_failed 走明确上游失败收敛（非 unknown、非 resultUnparsable）", func(t *testing.T) {
		_, db, bridge, _ := newComfyBridgeFixture(t)
		captured := &[]capturedOutcome{}
		svc := New(db, Deps{
			Poller: workflows.NewPoller(),
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
				*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
				return nil
			},
		})
		createWorkflowTask(t, db, "wf-comfy-upfail", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
		request, job := prepareSubmittedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-upfail")

		ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, "ComfyUI 节点报错", workflowsrepository.ComfyBridgeDispatchUpstreamFailed)
		if err != nil || !ok {
			t.Fatalf("upstream_failed complete ok=%v err=%v", ok, err)
		}
		stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-upfail")
		if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState == taskstate.DispatchUnknown {
			t.Fatalf("task=%+v, want failed without dispatch unknown", stored)
		}
		if len(*captured) != 1 {
			t.Fatalf("outcomes=%d, want 1", len(*captured))
		}
		outcome := (*captured)[0].outcome
		if outcome.Review || !outcome.Evidence.UpstreamFailed || outcome.Evidence.ResultPersistenceFailed || outcome.Evidence.UpstreamSucceeded {
			t.Fatalf("upstream_failed outcome=%+v, want confirmed upstream failure without review/resultPersistenceFailed", outcome)
		}
		reloaded, _ := workflowsrepository.NewStore(db).GetComfyBridgeRequest(request.ID)
		if workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(reloaded.CheckpointJSON) || workflowsrepository.ComfyBridgeCheckpointResultPersistenceFailed(reloaded.CheckpointJSON) {
			t.Fatalf("checkpoint=%s must be classified as upstream_failed", reloaded.CheckpointJSON)
		}
		// 同态重放幂等，跨态重放拒绝。
		if replay, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, "ComfyUI 节点报错", workflowsrepository.ComfyBridgeDispatchUpstreamFailed); err != nil || !replay {
			t.Fatalf("idempotent upstream_failed replay ok=%v err=%v", replay, err)
		}
		if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, "ComfyUI 节点报错", taskstate.DispatchUnknown); err == nil {
			t.Fatal("conflicting dispatch replay from upstream_failed to unknown must fail")
		}
		// 模拟回调落库请求后中断，验证 QueryBillingTask 与 GetWorkflowTask 刷新仍归类为确认上游失败。
		if err := db.Table("tasks").Where("id = ?", "wf-comfy-upfail").Updates(map[string]any{
			"status": taskstate.TaskStatusQueued, "error": "", "settlement_evidence_json": "",
		}).Error; err != nil {
			t.Fatal(err)
		}
		query, err := svc.QueryBillingTask(context.Background(), queryRequestForWorkflow("wf-comfy-upfail", "u1"))
		if err != nil {
			t.Fatal(err)
		}
		if query.Kind != "terminal" || query.Status != string(taskstate.TaskStatusFailed) || !query.Evidence.UpstreamFailed || query.Evidence.ResultPersistenceFailed {
			t.Fatalf("query upstream_failed=%+v", query)
		}
		*captured = (*captured)[:0]
		if _, err := svc.GetWorkflowTask(db, context.Background(), Actor{ID: "u1"}, "wf-comfy-upfail"); err != nil {
			t.Fatal(err)
		}
		if len(*captured) != 1 || (*captured)[0].outcome.Review || !(*captured)[0].outcome.Evidence.UpstreamFailed {
			t.Fatalf("refresh upstream_failed outcomes=%+v", *captured)
		}
	})

	t.Run("result_persistence_failed 置 resultUnparsable 并落证据转 uncertain 绝不静默退款", func(t *testing.T) {
		_, db, bridge, _ := newComfyBridgeFixture(t)
		captured := &[]capturedOutcome{}
		svc := New(db, Deps{
			Poller: workflows.NewPoller(),
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
				*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
				return nil
			},
		})
		createWorkflowTask(t, db, "wf-comfy-persistfail", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
		request, job := prepareSubmittedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-persistfail")

		ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "failed", nil, "生成产物超过大小上限", workflowsrepository.ComfyBridgeDispatchResultPersistenceFailed)
		if err != nil || !ok {
			t.Fatalf("result_persistence_failed complete ok=%v err=%v", ok, err)
		}
		stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-persistfail")
		if stored == nil || stored.Status != taskstate.TaskStatusFailed {
			t.Fatalf("task=%+v, want failed", stored)
		}
		if !strings.Contains(stored.SettlementEvidenceJSON, `"resultPersistenceFailed":true`) || !strings.Contains(stored.SettlementEvidenceJSON, `"upstreamSucceeded":true`) {
			t.Fatalf("evidence=%s, want resultPersistenceFailed + upstreamSucceeded", stored.SettlementEvidenceJSON)
		}
		if len(*captured) != 1 {
			t.Fatalf("outcomes=%d, want 1", len(*captured))
		}
		outcome := (*captured)[0].outcome
		if !outcome.Review || !outcome.Evidence.ResultPersistenceFailed || !outcome.Evidence.UpstreamSucceeded || outcome.Evidence.UpstreamFailed {
			t.Fatalf("result_persistence_failed outcome=%+v, want review + resultPersistenceFailed + upstreamSucceeded", outcome)
		}
		reloaded, _ := workflowsrepository.NewStore(db).GetComfyBridgeRequest(request.ID)
		if !workflowsrepository.ComfyBridgeCheckpointResultPersistenceFailed(reloaded.CheckpointJSON) || workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(reloaded.CheckpointJSON) {
			t.Fatalf("checkpoint=%s must be classified as result_persistence_failed", reloaded.CheckpointJSON)
		}
		// 模拟回调落库请求后中断，验证 QueryBillingTask 与 GetWorkflowTask 刷新仍走 resultPersistenceFailed + review。
		if err := db.Table("tasks").Where("id = ?", "wf-comfy-persistfail").Updates(map[string]any{
			"status": taskstate.TaskStatusQueued, "error": "", "settlement_evidence_json": "",
		}).Error; err != nil {
			t.Fatal(err)
		}
		query, err := svc.QueryBillingTask(context.Background(), queryRequestForWorkflow("wf-comfy-persistfail", "u1"))
		if err != nil {
			t.Fatal(err)
		}
		if query.Kind != "terminal" || query.Status != string(taskstate.TaskStatusFailed) || !query.Evidence.ResultPersistenceFailed || !query.Evidence.UpstreamSucceeded {
			t.Fatalf("query result_persistence_failed=%+v", query)
		}
		*captured = (*captured)[:0]
		if _, err := svc.GetWorkflowTask(db, context.Background(), Actor{ID: "u1"}, "wf-comfy-persistfail"); err != nil {
			t.Fatal(err)
		}
		if len(*captured) != 1 || !(*captured)[0].outcome.Review || !(*captured)[0].outcome.Evidence.ResultPersistenceFailed || !(*captured)[0].outcome.Evidence.UpstreamSucceeded {
			t.Fatalf("refresh result_persistence_failed outcomes=%+v", *captured)
		}
	})

	t.Run("rejected 确认未受理退款 + unknown 强制待核对 + 非法 dispatch 被拒绝", func(t *testing.T) {
		_, db, bridge, _ := newComfyBridgeFixture(t)
		captured := &[]capturedOutcome{}
		svc := New(db, Deps{
			Poller: workflows.NewPoller(),
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
				*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
				return nil
			},
		})
		createWorkflowTask(t, db, "wf-comfy-4s-rej", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
		_, rejJob := prepareInterruptedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-4s-rej")
		if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), rejJob.ID, rejJob.LeaseToken, "failed", nil, "非法态", "bogus_dispatch"); err == nil {
			t.Fatal("bogus dispatch state must be rejected with 400")
		}
		if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), rejJob.ID, rejJob.LeaseToken, "succeeded", map[string]any{}, "", workflowsrepository.ComfyBridgeDispatchUpstreamFailed); err == nil {
			t.Fatal("succeeded with non-empty dispatch state must be rejected")
		}
		if ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), rejJob.ID, rejJob.LeaseToken, "failed", nil, "参数被拒", "rejected"); err != nil || !ok {
			t.Fatalf("rejected ok=%v err=%v", ok, err)
		}
		createWorkflowTask(t, db, "wf-comfy-4s-unk", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
		_, unkJob := prepareSubmittedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-4s-unk")
		if ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), unkJob.ID, unkJob.LeaseToken, "failed", nil, "轮询超时", taskstate.DispatchUnknown); err != nil || !ok {
			t.Fatalf("unknown ok=%v err=%v", ok, err)
		}
		if len(*captured) != 2 {
			t.Fatalf("outcomes=%d want 2", len(*captured))
		}
		if (*captured)[0].outcome.Review || (*captured)[0].outcome.Evidence.SubmissionOutcome != "not_submitted" {
			t.Fatalf("rejected outcome=%+v", (*captured)[0].outcome)
		}
		if !(*captured)[1].outcome.Review || (*captured)[1].outcome.Evidence.SubmissionOutcome != "unknown" {
			t.Fatalf("unknown outcome=%+v", (*captured)[1].outcome)
		}
	})
}

// HIGH-04：已取得 promptID 的 ComfyUI Bridge 请求超时关单时，必须在 checkpoint_json 持久化写入 dispatch=unknown；
// ExpireComfyBridgeRequests、GetWorkflowTask 与 CompleteComfyBridge 遇到已拿到 promptID 或 dispatch=unknown 的失败，
// 一律收敛任务 failed + dispatch=unknown + 账单 uncertain，绝不静默退款。
func TestExpireComfyBridgeWithPromptIDPersistsUnknownAndConvergesUncertain(t *testing.T) {
	_, db, bridge, _ := newComfyBridgeFixture(t)
	captured := &[]capturedOutcome{}
	svc := New(db, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	createWorkflowTask(t, db, "wf-comfy-expire-prompt", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	request, _ := prepareSubmittedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-expire-prompt")

	// 将请求过期时间推到过去，模拟已拿到 promptID 后 ComfyUI Bridge 超时失联。
	past := time.Now().Add(-time.Minute)
	if err := db.Model(&workflowsmodel.ComfyBridgeRequest{}).Where("id = ?", request.ID).Update("expires_at", past).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 仓储层超时关单必须向 checkpoint_json 持久化写入 dispatch=unknown。
	expiredTaskIDs, _, err := workflowsrepository.NewStore(db).ExpireComfyBridgeRequests(bridge.ID)
	if err != nil || len(expiredTaskIDs) != 1 || expiredTaskIDs[0] != "wf-comfy-expire-prompt" {
		t.Fatalf("ExpireComfyBridgeRequests tasks=%v err=%v", expiredTaskIDs, err)
	}
	reloaded, err := workflowsrepository.NewStore(db).GetComfyBridgeRequest(request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != "failed" || !strings.Contains(reloaded.CheckpointJSON, `"dispatch":"unknown"`) || !workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(reloaded.CheckpointJSON) {
		t.Fatalf("expired submitted request must persist dispatch=unknown, got status=%q checkpoint=%s", reloaded.Status, reloaded.CheckpointJSON)
	}

	// 2. GetWorkflowTask 刷新该失败请求时必须按 unknown 收敛任务与账单 uncertain，绝不静默退款。
	if _, err := svc.GetWorkflowTask(db, context.Background(), Actor{ID: "u1"}, "wf-comfy-expire-prompt"); err != nil {
		t.Fatalf("GetWorkflowTask: %v", err)
	}
	stored, _ := generationrepository.NewStore(db).GetTask("wf-comfy-expire-prompt")
	if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("stored task=%+v, want failed + dispatch=unknown", stored)
	}
	if len(*captured) != 1 || !(*captured)[0].outcome.Review || (*captured)[0].outcome.Evidence.SubmissionOutcome != "unknown" || (*captured)[0].outcome.Evidence.UpstreamFailed {
		t.Fatalf("outcomes=%+v, want single review=true unknown outcome", *captured)
	}

	// 3. CompleteComfyBridge 收到已拿到 promptID 却被错标为 rejected 的失败回调时，也必须强制按 unknown 收敛为 uncertain。
	*captured = (*captured)[:0]
	createWorkflowTask(t, db, "wf-comfy-prompt-bad-reject", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	req2, job2 := prepareSubmittedComfyBridgeJob(t, svc, db, bridge, "wf-comfy-prompt-bad-reject")
	if ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job2.ID, job2.LeaseToken, "failed", nil, "错误回传 rejected", "rejected"); err != nil || !ok {
		t.Fatalf("CompleteComfyBridge ok=%v err=%v", ok, err)
	}
	reloaded2, _ := workflowsrepository.NewStore(db).GetComfyBridgeRequest(req2.ID)
	if !strings.Contains(reloaded2.CheckpointJSON, `"dispatch":"unknown"`) {
		t.Fatalf("submitted checkpoint must upgrade rejected to unknown, got %s", reloaded2.CheckpointJSON)
	}
	if len(*captured) != 1 || !(*captured)[0].outcome.Review || (*captured)[0].outcome.Evidence.SubmissionOutcome != "unknown" {
		t.Fatalf("submitted-with-rejected outcomes=%+v, want Review=true + unknown", *captured)
	}
}
