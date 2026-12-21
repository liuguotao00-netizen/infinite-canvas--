package service

import (
	"errors"
	logsservice "mfncanvas/internal/modules/logs/service"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/shared/protocol"
	"strings"
	"testing"
	"time"
)

func TestRecordTaskDiagnosticRedactsSecrets(t *testing.T) {
	task := &generationdto.Task{ID: "task-diag", Error: "failed https://cdn.example/a.png?token=secret"}
	RecordTaskDiagnostic(task, "execution", "provider_execution_failed", "unknown", "reconcile_submission", errors.New("timeout"))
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

func TestProviderRequestIsBillable(t *testing.T) {
	cases := []struct {
		method string
		kind   string
		want   bool
	}{
		{method: "POST", kind: "create", want: true},
		{method: "post", kind: "poll", want: true},
		{method: "POST", kind: "cancel", want: false},
		{method: "POST", kind: "upload", want: false},
		{method: "POST", kind: "cache-create", want: false},
		{method: "POST", kind: "cache-delete", want: false},
		{method: "GET", kind: "poll", want: false},
		{method: "DELETE", kind: "cancel", want: false},
		{method: "TASK", kind: "create", want: false},
	}
	for _, tc := range cases {
		if got := logsservice.ProviderRequestIsBillable(tc.method, tc.kind); got != tc.want {
			t.Fatalf("logsservice.ProviderRequestIsBillable(%q, %q)=%v want %v", tc.method, tc.kind, got, tc.want)
		}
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
	encoded, err := EncodeMediaCheckpoint(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeMediaCheckpoint(&generationdto.Task{MediaRecoveryJSON: encoded})
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Mode != "image" || len(decoded.Items) != 1 || decoded.Items[0].Reference.URL != checkpoint.Items[0].Reference.URL {
		t.Fatalf("decoded=%+v", decoded)
	}
	checkpoint.RefundedBilling = RefundedBillingCharge
	checkpoint.Items[0].ResourceID = "tasks/task-1/result-abc"
	checkpoint.Items[0].TempName = "result-abc"
	encoded, err = EncodeMediaCheckpoint(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err = DecodeMediaCheckpoint(&generationdto.Task{MediaRecoveryJSON: encoded})
	if err != nil {
		t.Fatal(err)
	}
	if decoded.RefundedBilling != RefundedBillingCharge || decoded.Items[0].ResourceID != "tasks/task-1/result-abc" || decoded.Items[0].TempName != "result-abc" {
		t.Fatalf("checkpoint fields=%+v", decoded)
	}
	failure := &MediaRecoveryError{Stage: "download", Retryable: true, Cause: errors.New("connection reset")}
	delay, ok := MediaRecoveryRetryDelay(decoded, failure, failure.Cause)
	if !ok || delay < 15*time.Second {
		t.Fatalf("delay=%s ok=%v", delay, ok)
	}
	decoded.Attempts = len(MediaRecoveryDelays())
	if _, ok := MediaRecoveryRetryDelay(decoded, failure, failure.Cause); ok {
		t.Fatal("exhausted attempts should stop retrying")
	}
	busy := &MediaRecoveryError{Stage: "download", Retryable: true, Cause: ErrMediaRecoveryBusy}
	decoded.Attempts = 0
	decoded.StartedAt = time.Now()
	delay, ok = MediaRecoveryRetryDelay(decoded, busy, ErrMediaRecoveryBusy)
	if !ok || delay != 5*time.Second {
		t.Fatalf("busy delay=%s ok=%v", delay, ok)
	}
}
