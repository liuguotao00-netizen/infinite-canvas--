package canvas

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	canvassvc "mfncanvas/internal/modules/canvas/service"
)

func TestCanvasHandlersRejectLegacyFieldDimensionKeys(t *testing.T) {
	endpoints, _ := newCanvasHandlerWithRedis(t, "test-legacy-field")
	leaseCalled := 0
	operationsCalled := 0
	endpoints.CanvasProjectsUseCases.ChangeCanvasEditLease = func(context.Context, string, canvassvc.CanvasEditLeaseRequest) (canvassvc.CanvasEditLeaseResult, error) {
		leaseCalled++
		return canvassvc.CanvasEditLeaseResult{ServerTime: "now"}, nil
	}
	endpoints.CanvasProjectsUseCases.ApplyCanvasOperations = func(context.Context, string, canvassvc.CanvasOperationsRequest) (canvassvc.CanvasOperationsResult, error) {
		operationsCalled++
		return canvassvc.CanvasOperationsResult{Revision: 2, Project: json.RawMessage(`{}`)}, nil
	}
	// 旧协议在 edit-lease 请求中携带 field：明确拒绝，不进入用例。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/canvas-projects/c1/edit-lease", bytes.NewBufferString(`{"nodeId":"n1","sessionId":"s1","action":"acquire","field":"title"}`))
	endpoints.ChangeCanvasEditLease(rec, req, "c1")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("legacy lease field status=%d body=%s", rec.Code, rec.Body.String())
	}
	if leaseCalled != 0 {
		t.Fatalf("legacy lease request must not reach use case: %d", leaseCalled)
	}
	// 旧协议在 editProofs 中携带 field：同样明确拒绝。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/canvas-projects/c1/operations", bytes.NewBufferString(`{"mutationId":"m1","baseRevision":1,"operations":[{"type":"set_field","field":"title","value":"a","beforeValue":"b"}],"editProofs":[{"nodeId":"n1","sessionId":"s1","token":"t1","field":"title"}]}`))
	endpoints.ApplyCanvasOperations(rec, req, "c1")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("legacy proof field status=%d body=%s", rec.Code, rec.Body.String())
	}
	if operationsCalled != 0 {
		t.Fatalf("legacy proof request must not reach use case: %d", operationsCalled)
	}
}
