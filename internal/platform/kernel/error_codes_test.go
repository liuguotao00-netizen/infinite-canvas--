package kernel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"testing"
)

func TestStatusForReasonMappings(t *testing.T) {
	cases := map[ErrorReason]int{
		ReasonInvalidArgument:              http.StatusBadRequest,
		ReasonInvalidPassword:              http.StatusBadRequest,
		ReasonPasswordMismatch:             http.StatusBadRequest,
		ReasonUnauthorized:                 http.StatusUnauthorized,
		ReasonForbidden:                    http.StatusForbidden,
		ReasonAccountDisabled:              http.StatusForbidden,
		ReasonNotFound:                     http.StatusNotFound,
		ReasonConflict:                     http.StatusConflict,
		ReasonIdempotencyKeyConflict:       http.StatusConflict,
		ReasonRefreshInProgress:            http.StatusConflict,
		ReasonCanvasResourcesMissing:       http.StatusConflict,
		ReasonCanvasMediaAssetsPending:     http.StatusConflict,
		ReasonCanvasFieldConflict:          http.StatusConflict,
		ReasonCanvasObjectMissing:          http.StatusConflict,
		ReasonCanvasEditLeaseConflict:      http.StatusConflict,
		ReasonCanvasRevisionConflict:       http.StatusConflict,
		ReasonCanvasSnapshotConflict:       http.StatusConflict,
		ReasonCanvasMutationIDReused:       http.StatusConflict,
		ReasonCanvasAgentBusy:              http.StatusConflict,
		ReasonAssetInUse:                   http.StatusConflict,
		ReasonCanvasVideoSourceUnavailable: http.StatusFailedDependency,
		ReasonCanvasVideoAnalysisBusy:      http.StatusTooManyRequests,
		ReasonCanvasVideoTooLarge:          http.StatusRequestEntityTooLarge,
		ReasonCanvasVideoNoDecoder:         http.StatusUnprocessableEntity,
		ReasonCanvasVideoExtractionFailed:  http.StatusUnprocessableEntity,
		ReasonStorageCapacityExceeded:      http.StatusForbidden,
		ReasonStorageReadOnly:              http.StatusForbidden,
		ReasonRateLimited:                  http.StatusTooManyRequests,
		ReasonDailyUploadExceeded:          http.StatusTooManyRequests,
		ReasonUploadSessionLimit:           http.StatusTooManyRequests,
		ReasonUploadFileTooLarge:           http.StatusRequestEntityTooLarge,
		ReasonUploadFileTypeNotAllowed:     http.StatusForbidden,
		ReasonUploadReservationExpired:     http.StatusConflict,
		ReasonInsufficientPoolCredits:      http.StatusPaymentRequired,
		ReasonRedeemInvalid:                http.StatusBadRequest,
		ReasonRedeemUsed:                   http.StatusBadRequest,
		ReasonRedeemExpired:                http.StatusBadRequest,
		ReasonRedeemBatchOnce:              http.StatusBadRequest,
		ReasonMembershipGroupMissing:       http.StatusBadRequest,
		ReasonUserGroupInUse:               http.StatusBadRequest,
		ReasonChannelNotAllowed:            http.StatusForbidden,
		ReasonAgentNotSupported:            http.StatusBadRequest,
		ReasonAgentBudgetExceeded:          http.StatusPaymentRequired,
		ReasonAgentPaymentUnresolved:       http.StatusConflict,
		ReasonOutputIncomplete:             http.StatusBadGateway,
		ReasonStepTimeout:                  http.StatusGatewayTimeout,
		ReasonAssetCountExceeded:           http.StatusForbidden,
		ReasonCanvasCountExceeded:          http.StatusForbidden,
		ReasonStructuredDataExceeded:       http.StatusForbidden,
		ReasonTaskDataExceeded:             http.StatusForbidden,
		ReasonTaskCountExceeded:            http.StatusForbidden,
		ReasonStorageOffloadBudget:         http.StatusServiceUnavailable,
		ReasonCSRFFailed:                   http.StatusForbidden,
		ReasonClientCanceled:               CodeClientClosedRequest,
		ReasonUnavailable:                  http.StatusServiceUnavailable,
		ReasonTimeout:                      http.StatusGatewayTimeout,
		ReasonInternal:                     http.StatusInternalServerError,
		ReasonBadGateway:                   http.StatusBadGateway,
		ReasonUpstreamDNSFailed:            http.StatusBadGateway,
		ReasonResourceAccessFailed:         http.StatusInternalServerError,
	}
	for reason, want := range cases {
		if got := StatusForReason(reason); got != want {
			t.Errorf("StatusForReason(%s)=%d want %d", reason, got, want)
		}
	}
	if got := StatusForReason(ErrorReason("unknown_reason")); got != http.StatusBadRequest {
		t.Errorf("StatusForReason(unknown)=%d want 400", got)
	}
	if got := ReasonForStatus(CodeClientClosedRequest); got != ReasonClientCanceled {
		t.Errorf("ReasonForStatus(499)=%q want %q", got, ReasonClientCanceled)
	}
}

// TestAllDefinedErrorReasonsExplicitlyMappedInStatusForReason 防止新增 ErrorReason 遗漏在 StatusForReason 中而默默落入 default。
func TestAllDefinedErrorReasonsExplicitlyMappedInStatusForReason(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "error_codes.go", nil, 0)
	if err != nil {
		t.Fatalf("parse error_codes.go: %v", err)
	}
	defined := map[string]bool{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			typIdent, ok := vs.Type.(*ast.Ident)
			if !ok || typIdent.Name != "ErrorReason" {
				continue
			}
			for _, name := range vs.Names {
				defined[name.Name] = true
			}
		}
	}
	if len(defined) == 0 {
		t.Fatal("未解析到任何 ErrorReason 常量")
	}

	mapped := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "StatusForReason" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			clause, ok := node.(*ast.CaseClause)
			if !ok || len(clause.List) == 0 {
				return true
			}
			for _, expr := range clause.List {
				if ident, ok := expr.(*ast.Ident); ok {
					mapped[ident.Name] = true
				}
			}
			return true
		})
	}

	for name := range defined {
		if !mapped[name] {
			t.Errorf("ErrorReason 常量 %s 未在 StatusForReason 中显式登记映射", name)
		}
	}
}
