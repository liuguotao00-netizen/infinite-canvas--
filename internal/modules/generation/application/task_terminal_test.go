package application

import (
	"errors"

	billingsvc "mfncanvas/internal/modules/billing/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/shared/protocol"
	"testing"
)

func TestBillingFailureHeuristics(t *testing.T) {
	store := openTestStore(t)

	if (billingsvc.SettlementSources{}).BillingFailureRequiresReview(store, "", "task", errors.New("timeout")) {
		t.Fatal("empty order should refund")
	}
	if !billingsvc.BillingFailureUncertain(errors.New("context deadline exceeded")) {
		t.Fatal("deadline should be uncertain")
	}
	if !billingsvc.BillingFailureUncertain(errors.New("提示词不能为空")) {
		t.Fatal("untyped failure should be uncertain")
	}
	if billingsvc.BillingFailureUncertain(settingssvc.BadRequest("提示词不能为空")) {
		t.Fatal("typed validation should not be uncertain")
	}
	if !billingsvc.BillingFailureUncertain(errors.New("upstream HTTP 524")) {
		t.Fatal("524 should be uncertain")
	}
}

func TestClassifyProviderCancellation(t *testing.T) {
	declarative := &declarativeProtocolStub{meta: protocol.Metadata{DetachedPolling: true, Cancel: "POST /v1/tasks/{{taskId}}/cancel", Poll: "GET /v1/tasks/{{taskId}}"}}
	if got := generationsvc.ClassifyProviderCancellation(declarative); got != generationsvc.ProviderCancelDeclarative {
		t.Fatalf("declarative=%s", got)
	}
	if got := generationsvc.ClassifyProviderCancellation(nil); got != generationsvc.ProviderCancelUnsupported {
		t.Fatalf("gemini without adapter=%s", got)
	}
	if got := generationsvc.ClassifyProviderCancellation(nil); got != generationsvc.ProviderCancelUnsupported {
		t.Fatalf("chat=%s", got)
	}
	pollOnly := &declarativeProtocolStub{meta: protocol.Metadata{DetachedPolling: true, Poll: "GET /poll"}}
	if got := generationsvc.ClassifyProviderCancellation(pollOnly); got != generationsvc.ProviderCancelUnsupported {
		t.Fatalf("poll only=%s", got)
	}
}

func TestAudioEvidenceFromResultUsesDurationMetadataWithoutBytes(t *testing.T) {
	ms, source, errMsg := audioEvidenceFromResult(map[string]any{"audio": map[string]any{"durationMs": 90000}})
	if ms != 90000 || source != "metadata" || errMsg != "" {
		t.Fatalf("ms=%d source=%s err=%q", ms, source, errMsg)
	}
	if ms, source, errMsg := audioEvidenceFromResult(map[string]any{"media": []any{map[string]any{"mediaType": "audio", "url": "https://cdn.example/a.mp3"}}}); ms != 0 || source != "unavailable" || errMsg == "" {
		t.Fatalf("missing duration should be unavailable: ms=%d source=%s err=%q", ms, source, errMsg)
	}
}

func TestAdminRefundedBillingAction(t *testing.T) {
	if got, err := adminRefundedBillingAction("settled", "charge"); err != nil || got != "" {
		t.Fatalf("settled got=%q err=%v", got, err)
	}
	if got, err := adminRefundedBillingAction("refunded", "waive"); err != nil || got != generationsvc.RefundedBillingWaive {
		t.Fatalf("waive got=%q err=%v", got, err)
	}
	if _, err := adminRefundedBillingAction("refunded", ""); err == nil {
		t.Fatal("refunded order requires charge or waive")
	}
}

func TestHandleCancelledResultWithoutBillingOrder(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	if err := svc.handleCancelledResult(store, generationdto.Task{ID: "task-cancel"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.markPreparationFailure(store, nil, "准备失败", nil, false, ""); err != nil {
		t.Fatal(err)
	}
}
