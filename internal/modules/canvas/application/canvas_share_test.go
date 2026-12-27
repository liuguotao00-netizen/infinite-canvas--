package application

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvassvc "mfncanvas/internal/modules/canvas/service"
)

func TestSharedResourceOwnerAllowlist(t *testing.T) {
	store := testdb.OpenTestDB(t)
	owner, projectID := "owner-white", "project-white"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	project := canvasmodel.CanvasProject{
		OwnerKey: owner, ID: projectID, Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"id":"` + projectID + `","title":"t","nodes":[{"id":"n1","type":"image","metadata":{"storageKey":"resource:res-allowed"}}],"connections":[]}`,
	}
	if err := store.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	status, err := canvassvc.CreateCanvasShare(store, owner, projectID, canvassvc.CanvasShareRequest{})
	if err != nil {
		t.Fatal(err)
	}
	svc := CanvasProjects{CanvasDocumentService: CanvasDocumentService{Store: store}}
	if got, err := svc.SharedResourceOwner(status.Token, "res-allowed"); err != nil || got != owner {
		t.Fatalf("allowed resource owner=%q err=%v", got, err)
	}
	if _, err := svc.SharedResourceOwner(status.Token, "res-other-user"); err == nil {
		t.Fatal("resource outside share allowlist must be rejected")
	}
	if _, err := svc.SharedResourceOwner(status.Token, "res-allowed"); err != nil && err != gorm.ErrRecordNotFound {
		t.Fatalf("unexpected error: %v", err)
	}
}
