package service

import (
	"context"
	"testing"

	"mfncanvas/internal/platform/observability"
)

func TestTaskTraceIDsPropagatesRequestContext(t *testing.T) {
	ctx := observability.WithRequestID(observability.WithTraceID(context.Background(), "trace-abc"), "req-xyz")
	traceID, requestID := TaskTraceIDs(ctx)
	if traceID != "trace-abc" || requestID != "req-xyz" {
		t.Fatalf("trace=%q request=%q", traceID, requestID)
	}
	fallbackTrace, fallbackRequest := TaskTraceIDs(context.Background())
	if fallbackTrace == "" || fallbackRequest == "" || fallbackTrace == fallbackRequest {
		t.Fatalf("expected generated trace/request ids, got trace=%q request=%q", fallbackTrace, fallbackRequest)
	}
}
