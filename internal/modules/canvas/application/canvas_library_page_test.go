package application

import (
	"context"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"testing"
)

func TestCurrentUserCanvasProjectsPageEnforcesMaxPage1000(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := CanvasDocumentService{
		Store:    db,
		OwnerKey: func(context.Context) (string, error) { return "u-page-limit", nil },
	}
	if _, err := svc.CurrentUserCanvasProjectsPage(context.Background(), 1001, 20, "", ""); err == nil {
		t.Fatal("page=1001 must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != http.StatusBadRequest {
		t.Fatalf("page=1001 err=%v, want 400 AppError", err)
	}
	page, err := svc.CurrentUserCanvasProjectsPage(context.Background(), 1000, 20, "", "")
	if err != nil {
		t.Fatalf("page=1000 should be allowed, got err=%v", err)
	}
	if page.Page != 1000 {
		t.Fatalf("page.Page = %d, want 1000", page.Page)
	}
}
