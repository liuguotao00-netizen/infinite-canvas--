package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

func TestBillingFailureHeuristics(t *testing.T) {
	if taskBilling().BillingFailureRequiresReview("", "task", errors.New("timeout")) {
		t.Fatal("empty order should refund")
	}
	if !billingFailureUncertain(errors.New("context deadline exceeded")) {
		t.Fatal("deadline should be uncertain")
	}
	if billingFailureUncertain(errors.New("提示词不能为空")) {
		t.Fatal("explicit validation should not be uncertain")
	}
	if !billingFailureUncertain(errors.New("upstream HTTP 524")) {
		t.Fatal("524 should be uncertain")
	}
}

func TestRecordTaskDiagnosticRedactsSecrets(t *testing.T) {
	task := &model.Task{ID: "task-diag", Error: "failed https://cdn.example/a.png?token=secret"}
	recordTaskDiagnostic(task, "execution", "provider_execution_failed", "unknown", "reconcile_submission", errors.New("timeout"))
	if task.Diagnostic == nil || task.Diagnostic.SafeMessage == "" {
		t.Fatal("missing diagnostic")
	}
	if strings.Contains(task.Diagnostic.SafeMessage, "token") || strings.Contains(task.Diagnostic.SafeMessage, "https://") {
		t.Fatalf("secret leaked: %s", task.Diagnostic.SafeMessage)
	}
	if task.ExecutionDiagnosticJSON == "" || task.Diagnostic.SubmissionOutcome != "unknown" || task.Diagnostic.TaskSubmitted {
		t.Fatalf("diagnostic=%+v json=%s", task.Diagnostic, task.ExecutionDiagnosticJSON)
	}
}

func TestClassifyProviderCancellation(t *testing.T) {
	declarative := &declarativeProtocolStub{meta: protocol.Metadata{DetachedPolling: true, Cancel: "POST /v1/tasks/{{taskId}}/cancel", Poll: "GET /v1/tasks/{{taskId}}"}}
	if got := classifyProviderCancellation(declarative, "custom-video"); got != providerCancelDeclarative {
		t.Fatalf("declarative=%s", got)
	}
	if got := classifyProviderCancellation(declarative, string(model.ChannelInterfaceVolcengineArkVideo)); got != providerCancelDeclarative {
		t.Fatalf("volc declarative=%s", got)
	}
	if got := classifyProviderCancellation(nil, string(model.ChannelInterfaceGeminiVeo)); got != providerCancelHandwrittenMissing {
		t.Fatalf("gemini=%s", got)
	}
	if got := classifyProviderCancellation(nil, string(model.ChannelInterfaceVolcengineArkSeedance25)); got != providerCancelHandwrittenMissing {
		t.Fatalf("seedance=%s", got)
	}
	if got := classifyProviderCancellation(nil, "chat-completion"); got != providerCancelUnsupported {
		t.Fatalf("chat=%s", got)
	}
	pollOnly := &declarativeProtocolStub{meta: protocol.Metadata{DetachedPolling: true, Poll: "GET /poll"}}
	if got := classifyProviderCancellation(pollOnly, "custom-video"); got != providerCancelUnsupported {
		t.Fatalf("poll only=%s", got)
	}
}

func TestHandleSuccessWithoutBillingOrder(t *testing.T) {
	if err := handleSuccess(&model.Task{ID: "task-ok"}); err != nil {
		t.Fatal(err)
	}
	if err := handleCancelledResult(model.Task{ID: "task-cancel"}); err != nil {
		t.Fatal(err)
	}
	if err := markPreparationFailure(nil, "准备失败", nil, false, ""); err != nil {
		t.Fatal(err)
	}
}

func TestMediaCheckpointRoundTripAndRetryDelay(t *testing.T) {
	prev := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "p1-media-checkpoint-test"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prev })

	checkpoint := &mediaCheckpoint{
		Mode: "image", StartedAt: time.Now(),
		Items: []mediaCheckpointItem{{Reference: protocol.MediaReference{URL: "https://cdn.example/a.png", MIMEType: "image/png"}}},
	}
	encoded, err := encodeMediaCheckpoint(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeMediaCheckpoint(&model.Task{MediaRecoveryJSON: encoded})
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Mode != "image" || len(decoded.Items) != 1 || decoded.Items[0].Reference.URL != checkpoint.Items[0].Reference.URL {
		t.Fatalf("decoded=%+v", decoded)
	}
	failure := &mediaRecoveryError{stage: "download", retryable: true, cause: errors.New("connection reset")}
	delay, ok := mediaRecoveryRetryDelay(decoded, failure, failure.cause)
	if !ok || delay < 15*time.Second {
		t.Fatalf("delay=%s ok=%v", delay, ok)
	}
	decoded.Attempts = len(mediaRecoveryDelays)
	if _, ok := mediaRecoveryRetryDelay(decoded, failure, failure.cause); ok {
		t.Fatal("exhausted attempts should stop retrying")
	}
	busy := &mediaRecoveryError{stage: "download", retryable: true, cause: errMediaRecoveryBusy}
	decoded.Attempts = 0
	decoded.StartedAt = time.Now()
	delay, ok = mediaRecoveryRetryDelay(decoded, busy, errMediaRecoveryBusy)
	if !ok || delay != 5*time.Second {
		t.Fatalf("busy delay=%s ok=%v", delay, ok)
	}
}
