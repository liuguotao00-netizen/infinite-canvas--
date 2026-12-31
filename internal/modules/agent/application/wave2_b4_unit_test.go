package application

import (
	"context"
	"errors"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

type stubAnchorCardSyncPort struct {
	saveCharErr error
	saveProdErr error
	card        agentdto.AnchorCardRecord
	getErr      error
	getCalls    int
}

func (s *stubAnchorCardSyncPort) SearchCards(context.Context, agentdto.AnchorCardSearchRequest) (agentdto.AnchorCardSearchResult, error) {
	return agentdto.AnchorCardSearchResult{}, nil
}

func (s *stubAnchorCardSyncPort) GetCard(context.Context, string, string, string) (agentdto.AnchorCardRecord, error) {
	s.getCalls++
	return s.card, s.getErr
}

func (s *stubAnchorCardSyncPort) VerifyMediaResources(context.Context, string, []agentdto.AnchorMediaResourceCheck) error {
	return nil
}

func (s *stubAnchorCardSyncPort) ResolveUserVoice(context.Context, string, string) (agentdto.AnchorVoiceInfo, error) {
	return agentdto.AnchorVoiceInfo{}, nil
}

func (s *stubAnchorCardSyncPort) SaveCharacterCard(context.Context, agentdto.SaveAnchorCharacterCardRequest) (agentdto.AnchorCardRecord, error) {
	return s.card, s.saveCharErr
}

func (s *stubAnchorCardSyncPort) SaveProductCard(context.Context, agentdto.SaveAnchorProductCardRequest) (agentdto.AnchorCardRecord, error) {
	return s.card, s.saveProdErr
}

func TestApplyFrozenAnchorCardSyncReplayConflictIdempotentAndFirstRunConflictFails(t *testing.T) {
	port := &stubAnchorCardSyncPort{
		saveCharErr: kernel.Conflict("角色卡版本冲突"),
		card:        agentdto.AnchorCardRecord{ID: "ccard_1", Kind: "character", Name: "林晚", Revision: 3},
	}
	syncPayload := &agentdto.FrozenAnchorCardSync{
		Kind: "character",
		Character: &agentdto.SaveAnchorCharacterCardRequest{
			UserID:           "u1",
			CardID:           "ccard_1",
			Create:           false,
			ExpectedRevision: 2,
			Name:             "林晚",
		},
	}

	// 首次执行遇 409 Conflict 必须返回确定性 4xx，不吞掉并行修改冲突。
	err := applyFrozenAnchorCardSync(context.Background(), port, syncPayload, false)
	if detErr, ok := isDeterministicAnchorSyncError(err); !ok || detErr.Status != 409 {
		t.Fatalf("首次同步遇 409 必须返回确定性 409 AppError，实际 err=%v", err)
	}
	if port.getCalls != 0 {
		t.Fatalf("首次同步不应触发重放回查 GetCard，实际调用 %d 次", port.getCalls)
	}

	// 崩溃重放（observeCanvasAction）遇 409 且当前 Revision == ExpectedRevision+1，说明前次卡库已提交，应幂等放行。
	if err := applyFrozenAnchorCardSync(context.Background(), port, syncPayload, true); err != nil {
		t.Fatalf("崩溃重放遇 Revision==ExpectedRevision+1 应幂等放行，实际 err=%v", err)
	}
	if port.getCalls != 1 {
		t.Fatalf("期望调用 1 次 GetCard 校验重放版本，实际 %d", port.getCalls)
	}

	// 崩溃重放若 Revision 跳变超过 +1 或名称已被并发修改，仍应返回冲突。
	port.card.Name = "用户并发改名"
	if err := applyFrozenAnchorCardSync(context.Background(), port, syncPayload, true); err == nil {
		t.Fatal("名称与冻结载荷不一致时不得误判幂等放行")
	}
	port.card.Name = "林晚"
	port.card.Revision = 4
	if err := applyFrozenAnchorCardSync(context.Background(), port, syncPayload, true); err == nil {
		t.Fatal("Revision != ExpectedRevision+1 时不得误判幂等放行")
	}
}

func TestApplyFrozenAnchorCardSyncProductReplayConflictIdempotent(t *testing.T) {
	port := &stubAnchorCardSyncPort{
		saveProdErr: kernel.Conflict("商品卡版本冲突"),
		card:        agentdto.AnchorCardRecord{ID: "pcard_1", Kind: "product", Name: "降噪耳机", Revision: 6},
	}
	syncPayload := &agentdto.FrozenAnchorCardSync{
		Kind: "product",
		Product: &agentdto.SaveAnchorProductCardRequest{
			UserID:           "u1",
			CardID:           "pcard_1",
			Create:           false,
			ExpectedRevision: 5,
			Name:             "降噪耳机",
		},
	}
	if err := applyFrozenAnchorCardSync(context.Background(), port, syncPayload, true); err != nil {
		t.Fatalf("商品卡崩溃重放 Revision==ExpectedRevision+1 应幂等放行，实际 err=%v", err)
	}
}

func TestDeterministicErrorClassifiers(t *testing.T) {
	for _, err := range []error{kernel.BadRequest("bad"), kernel.Forbidden("deny"), kernel.NotFound("missing")} {
		if !isDeterministicBatchActivateError(err) {
			t.Fatalf("期望判定为确定性批量激活错误: %v", err)
		}
		if _, ok := isDeterministicAnchorSyncError(err); !ok {
			t.Fatalf("期望判定为确定性锚点卡同步错误: %v", err)
		}
	}
	if isDeterministicBatchActivateError(kernel.Conflict("cas")) {
		t.Fatal("409 属于并发 CAS 冲突，不应被批量激活误判为永久失效")
	}
	if _, ok := isDeterministicAnchorSyncError(kernel.Conflict("rev")); !ok {
		t.Fatal("锚点卡同步 409 应被判定为确定性错误")
	}
	if isDeterministicBatchActivateError(errors.New("network timeout")) {
		t.Fatal("未知网络错误不应判定为确定性批量激活错误")
	}
	if _, ok := isDeterministicAnchorSyncError(errors.New("network timeout")); ok {
		t.Fatal("未知网络错误不应判定为确定性锚点卡同步错误")
	}
}
