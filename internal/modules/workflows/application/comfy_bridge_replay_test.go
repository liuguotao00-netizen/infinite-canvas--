package application

import (
	"context"
	"errors"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"
	"mfncanvas/internal/modules/workflows"
	"mfncanvas/internal/modules/workflows/model"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
)

func newComfyBridgeFixture(t *testing.T) (Service, *gorm.DB, workflowsdto.ComfyBridge, string) {
	t.Helper()
	db := testdb.OpenTestDB(t)
	svc := New(db, Deps{Poller: workflows.NewPoller()})
	registration, err := workflowssvc.RegisterComfyBridge(db, "personal", "owner-1", "测试桥接")
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := workflowssvc.AuthenticateComfyBridge(db, registration.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := workflowssvc.HeartbeatComfyBridge(db, bridge.ID, map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	bridge, err = workflowssvc.AuthenticateComfyBridge(db, registration.Token)
	if err != nil {
		t.Fatal(err)
	}
	return svc, db, bridge, registration.Token
}

func comfyBridgeRef(bridge workflowsdto.ComfyBridge) ComfyBridgeRef {
	return ComfyBridgeRef{ID: bridge.ID, OwnerScope: bridge.OwnerScope, OwnerID: bridge.OwnerID}
}

func TestComfyBridgePollLeaseReplayAndCleanupAck(t *testing.T) {
	svc, db, bridge, _ := newComfyBridgeFixture(t)
	queued, err := svc.QueueComfyBridge(svc.store, "personal", "owner-1", bridge.ID, "", "inspect_workflow", map[string]any{"workflowId": "wf-1"})
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	// 同请求可先确认上一结果清理；先完成一轮再验证清理确认幂等。
	job, err := svc.PollComfyBridge(context.Background(), comfyBridgeRef(bridge), "inspect")
	if err != nil || job == nil || job.ID != queued.ID || job.LeaseToken == "" {
		t.Fatalf("poll job=%#v err=%v", job, err)
	}
	if second, err := svc.PollComfyBridge(context.Background(), comfyBridgeRef(bridge), "inspect"); err != nil || second != nil {
		t.Fatalf("leased request must not be claimed twice: %#v err=%v", second, err)
	}

	// 错误租约不得续期或回传。
	if _, accepted, err := workflowssvc.RenewComfyBridgeLease(db, bridge.ID, job.ID, "wrong-token", map[string]any{"step": 1}); err != nil || accepted {
		t.Fatalf("wrong lease renewal accepted=%v err=%v", accepted, err)
	}
	if expiresAt, accepted, err := workflowssvc.RenewComfyBridgeLease(db, bridge.ID, job.ID, job.LeaseToken, map[string]any{"step": 1}); err != nil || !accepted || !expiresAt.After(time.Now()) {
		t.Fatalf("renewal expires=%v accepted=%v err=%v", expiresAt, accepted, err)
	}
	checkpointed, err := svc.PollComfyBridge(context.Background(), comfyBridgeRef(bridge), "inspect")
	if err != nil || checkpointed != nil {
		// 已领取任务不会被重复领取；检查点通过仓储读回。
		t.Fatalf("unexpected second claim %#v err=%v", checkpointed, err)
	}

	// 错误租约回传失败。
	if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, "wrong-token", "succeeded", map[string]any{"workflowJson": map[string]any{"1": map[string]any{}}}, "", ""); !errors.Is(err, workflowsdto.ErrComfyBridgeLeaseLost) {
		t.Fatalf("wrong lease complete err=%v", err)
	}
	result := map[string]any{"workflowJson": map[string]any{"1": map[string]any{"class_type": "SaveImage"}}}
	ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "succeeded", result, "", "")
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	// 完全相同结果的重放幂等返回 true；结果不一致必须拒绝。
	replay, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "succeeded", result, "", "")
	if err != nil || !replay {
		t.Fatalf("idempotent replay ok=%v err=%v", replay, err)
	}
	if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "succeeded", map[string]any{"workflowJson": map[string]any{"2": map[string]any{}}}, "", ""); !errors.Is(err, workflowsdto.ErrComfyBridgeLeaseLost) {
		t.Fatalf("conflicting replay err=%v", err)
	}

	// 清理确认：错误 token 拒绝，正确 token 幂等确认。
	if _, err := svc.ConfirmComfyBridgeResultCleanup(comfyBridgeRef(bridge), job.ID, "wrong-token"); !errors.Is(err, workflowsdto.ErrComfyBridgeLeaseLost) {
		t.Fatalf("wrong cleanup token err=%v", err)
	}
	for i := 0; i < 2; i++ {
		confirmed, err := svc.ConfirmComfyBridgeResultCleanup(comfyBridgeRef(bridge), job.ID, job.LeaseToken)
		if err != nil || !confirmed {
			t.Fatalf("cleanup ack #%d confirmed=%v err=%v", i, confirmed, err)
		}
	}
}

func TestComfyBridgeRejectsExpiredRequestAndForeignBridge(t *testing.T) {
	svc, db, bridge, token := newComfyBridgeFixture(t)
	queued, err := svc.QueueComfyBridge(svc.store, "personal", "owner-1", bridge.ID, "", "inspect_workflow", map[string]any{"workflowId": "wf-expired"})
	if err != nil {
		t.Fatal(err)
	}
	job, err := svc.PollComfyBridge(context.Background(), comfyBridgeRef(bridge), "inspect")
	if err != nil || job == nil {
		t.Fatalf("poll job=%#v err=%v", job, err)
	}
	if err := svc.store.Model(&model.ComfyBridgeRequest{}).Where("id = ?", queued.ID).Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "succeeded", map[string]any{"workflowJson": map[string]any{"1": map[string]any{}}}, "", ""); !errors.Is(err, workflowsdto.ErrComfyBridgeLeaseLost) {
		t.Fatalf("expired complete err=%v", err)
	}

	otherRegistration, err := workflowssvc.RegisterComfyBridge(db, "personal", "owner-2", "另一桥接")
	if err != nil {
		t.Fatal(err)
	}
	otherBridge, err := workflowssvc.AuthenticateComfyBridge(db, otherRegistration.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := workflowssvc.HeartbeatComfyBridge(db, otherBridge.ID, map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	otherBridge, _ = workflowssvc.AuthenticateComfyBridge(db, otherRegistration.Token)
	if _, ok, err := workflowsrepositoryGetRequest(svc.store, queued.ID); err != nil || !ok {
		t.Fatalf("queued request missing ok=%v err=%v", ok, err)
	}
	if _, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(otherBridge), queued.ID, job.LeaseToken, "succeeded", map[string]any{"workflowJson": map[string]any{"1": map[string]any{}}}, "", ""); !errors.Is(err, workflowsdto.ErrComfyBridgeLeaseLost) {
		t.Fatalf("foreign bridge complete err=%v", err)
	}
	if token == "" {
		t.Fatal("expected token")
	}
}

func workflowsrepositoryGetRequest(db *gorm.DB, id string) (model.ComfyBridgeRequest, bool, error) {
	var item model.ComfyBridgeRequest
	if err := db.First(&item, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.ComfyBridgeRequest{}, false, nil
		}
		return model.ComfyBridgeRequest{}, false, err
	}
	return item, true, nil
}
