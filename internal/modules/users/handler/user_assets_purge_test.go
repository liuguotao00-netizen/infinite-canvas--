package users

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeleteAndBatchDeleteUserAssetsPurgeFlag(t *testing.T) {
	var gotIDs []string
	var gotPurge bool
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u-purge", Username: "u-purge"}, true
		},
		UserAssetsUseCases: UserAssetsUseCases{
			DeleteCurrentAssets: func(_ AuthUser, ids []string, purge bool) error {
				gotIDs = append([]string(nil), ids...)
				gotPurge = purge
				return nil
			},
		},
	}

	// 1) 单删默认 purge=false。
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/assets/a1", nil)
	rec := httptest.NewRecorder()
	endpoints.DeleteUserAsset(rec, req, "a1")
	if rec.Code != http.StatusOK || gotPurge || len(gotIDs) != 1 || gotIDs[0] != "a1" {
		t.Fatalf("single delete default: code=%d ids=%v purge=%v", rec.Code, gotIDs, gotPurge)
	}

	// 2) 单删 ?purge=true。
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/assets/a1?purge=true", nil)
	rec = httptest.NewRecorder()
	endpoints.DeleteUserAsset(rec, req, "a1")
	if rec.Code != http.StatusOK || !gotPurge || len(gotIDs) != 1 || gotIDs[0] != "a1" {
		t.Fatalf("single delete purge=true: code=%d ids=%v purge=%v", rec.Code, gotIDs, gotPurge)
	}

	// 3) 批删默认 purge=false。
	req = httptest.NewRequest(http.MethodPost, "/api/v1/assets/batch-delete", bytes.NewBufferString(`{"ids":["a1","a2"]}`))
	rec = httptest.NewRecorder()
	endpoints.BatchDeleteUserAssets(rec, req)
	if rec.Code != http.StatusOK || gotPurge || len(gotIDs) != 2 {
		t.Fatalf("batch delete default: code=%d ids=%v purge=%v", rec.Code, gotIDs, gotPurge)
	}

	// 4) 批删携带 purge=true。
	req = httptest.NewRequest(http.MethodPost, "/api/v1/assets/batch-delete", bytes.NewBufferString(`{"ids":["a1","a2"],"purge":true}`))
	rec = httptest.NewRecorder()
	endpoints.BatchDeleteUserAssets(rec, req)
	if rec.Code != http.StatusOK || !gotPurge || len(gotIDs) != 2 {
		t.Fatalf("batch delete purge=true: code=%d ids=%v purge=%v", rec.Code, gotIDs, gotPurge)
	}
}
