package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"mfncanvas/internal/shared/userprincipal"
)

func TestAdminSaveUserRejectsUnknownFieldsAndAcceptsWhitelist(t *testing.T) {
	var captured AdminUserSaveRequest
	called := 0
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "admin-1", Role: "admin"}, true
		},
		AdminUsersDetailUseCases: AdminUsersDetailUseCases{
			AdminSaveUser: func(_ context.Context, _ userprincipal.Actor, request AdminUserSaveRequest) (AdminUserView, error) {
				called++
				captured = request
				return AdminUserView{ID: "u1", Username: request.Username, Credits: 1}, nil
			},
		},
	}
	bad := `{"id":"u1","username":"alice","allowCustomChannel":true}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/admin/users", bytes.NewBufferString(bad))
	endpoints.AdminSaveUser(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status=%d body=%s", rec.Code, rec.Body.String())
	}
	if called != 0 {
		t.Fatal("unknown field must be rejected before usecase call")
	}
	badCredits := `{"id":"u1","username":"alice","credits":999}`
	rec = httptest.NewRecorder()
	endpoints.AdminSaveUser(rec, httptest.NewRequest(http.MethodPost, "/api/admin/users", bytes.NewBufferString(badCredits)))
	if rec.Code != http.StatusBadRequest || called != 0 {
		t.Fatalf("credits field must be rejected: status=%d called=%d", rec.Code, called)
	}
	good := `{"id":"u1","username":"alice","phone":"13800000000","role":"user","status":"active","userGroup":"default","password":"Secret123!"}`
	rec = httptest.NewRecorder()
	endpoints.AdminSaveUser(rec, httptest.NewRequest(http.MethodPost, "/api/admin/users", bytes.NewBufferString(good)))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid save status=%d body=%s", rec.Code, rec.Body.String())
	}
	if called != 1 || captured.Username != "alice" || captured.UserGroup != "default" || captured.Password != "Secret123!" {
		t.Fatalf("captured request=%+v called=%d", captured, called)
	}
	var payload struct {
		Data AdminUserView `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || payload.Data.ID != "u1" || payload.Data.Credits != 1 {
		t.Fatalf("response=%s err=%v", rec.Body.String(), err)
	}
}
