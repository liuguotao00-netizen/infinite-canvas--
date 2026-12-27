package storage

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	storagedto "mfncanvas/internal/modules/storage/dto"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

func TestP3_HB5_AdminSaveStorageSettingsRejectsEmptyActorID(t *testing.T) {
	called := false
	ep := Endpoints{
		UserFromContext: func(context.Context) (userprincipal.AuthUser, bool) {
			return userprincipal.AuthUser{ID: "   "}, true
		},
		StorageUseCases: StorageUseCases{
			SaveAdminStorageSettings: func(string, storagedto.PrivateStorageSetting) (storagedto.AdminPrivateStorageSettingView, error) {
				called = true
				return storagedto.AdminPrivateStorageSettingView{}, nil
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/admin/settings/storage", bytes.NewBufferString(`{"mode":"server_s3"}`))
	rec := httptest.NewRecorder()
	ep.AdminSaveStorageSettings(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for empty actorID, got %d body=%s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("use case must not be invoked when actorID is empty")
	}
}
