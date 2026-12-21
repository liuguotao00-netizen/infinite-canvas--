package application

import (
	"context"
	"testing"

	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/database"
)

func TestSaveUserStrictFieldsAndSessionRevokeInput(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := New(store, Deps{})
	saved, err := svc.SaveUser(context.Background(), nil, "admin-1", userssvc.AuthAccount{
		Username: "alice-edit", Phone: "", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if saved.ID == "" || saved.Password != "" || saved.Username != "alice-edit" {
		t.Fatalf("saved=%+v", saved)
	}
	updated, err := svc.SaveUser(context.Background(), nil, "admin-1", userssvc.AuthAccount{
		ID: saved.ID, Username: "alice-edited", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, "")
	if err != nil {
		t.Fatalf("edit user: %v", err)
	}
	if updated.Username != "alice-edited" || updated.Role != userssvc.AuthRoleAdmin || updated.Status != userssvc.AuthStatusBan || updated.Password != "" {
		t.Fatalf("updated=%+v", updated)
	}
	if _, err := svc.SaveUser(context.Background(), nil, "admin-1", userssvc.AuthAccount{Username: "bob-bad", Role: userssvc.AuthRoleUser}, ""); err == nil {
		t.Fatal("create without password must fail")
	}
}
