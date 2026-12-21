package application

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
)

func TestCaptureGenerationSnapshotUsesOriginalRequestBeforeTruncation(t *testing.T) {
	body := `{"prompt":"` + strings.Repeat("a", logssvc.ApiLogRequestTextLimit+1024) + `"}`
	call := logsdto.ApiCallLog{
		ID: "log-large-snapshot", UserID: "u-large", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "image", RequestBody: body, CreatedAt: time.Now(), StartedAt: time.Now(), Path: "/gen", Method: "POST",
	}
	svc := New(nil, Deps{})
	svc.captureAPILogGenerationFromBody(&call, body, len(body) > logssvc.ApiLogRequestTextLimit)
	if call.GenerationContentJSON == "" {
		t.Fatal("expected generation snapshot from original body")
	}
	var snapshot logssvc.ApiLogGenerationSnapshot
	if err := json.Unmarshal([]byte(call.GenerationContentJSON), &snapshot); err != nil {
		t.Fatal(err)
	}
	if !snapshot.Incomplete {
		t.Fatalf("snapshot should be marked incomplete when body truncated: %+v", snapshot)
	}
}
