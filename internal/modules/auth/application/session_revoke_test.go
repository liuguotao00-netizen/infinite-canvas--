package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	authmodel "mfncanvas/internal/modules/auth/model"
	authrepository "mfncanvas/internal/modules/auth/repository"
	userssvc "mfncanvas/internal/modules/users/service"
)

func TestSaveUserAndDeleteUserRevokeSessionsInTransaction(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{})
	saved, err := svc.SaveUser(context.Background(), nil, "admin-1", userssvc.AuthAccount{
		Username: "revoke-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	session := authmodel.UserSession{
		ID: "sess-save", UserID: saved.ID, JTI: "jti-save", RefreshTokenHash: "hash-save",
		CreatedAt: "2026-01-01T00:00:00Z", LastSeenAt: "2026-01-01T00:00:00Z", ExpiresAt: "2099-01-01T00:00:00Z",
	}
	if err := authrepository.NewStore(store).SaveSession(session); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveUser(context.Background(), nil, "admin-1", userssvc.AuthAccount{
		ID: saved.ID, Username: "revoke-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, ""); err != nil {
		t.Fatal(err)
	}
	updated, ok, err := authrepository.NewStore(store).GetSessionByID("sess-save")
	if err != nil || !ok || updated.RevokedAt == "" {
		t.Fatalf("save user must revoke sessions, session=%+v ok=%v err=%v", updated, ok, err)
	}

	created, err := svc.SaveUser(context.Background(), nil, "admin-1", userssvc.AuthAccount{
		Username: "delete-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	if err := authrepository.NewStore(store).SaveSession(authmodel.UserSession{
		ID: "sess-del", UserID: created.ID, JTI: "jti-del", RefreshTokenHash: "hash-del",
		CreatedAt: "2026-01-01T00:00:00Z", LastSeenAt: "2026-01-01T00:00:00Z", ExpiresAt: "2099-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(context.Background(), nil, "admin-1", created.ID); err != nil {
		t.Fatal(err)
	}
	deletedSession, ok, err := authrepository.NewStore(store).GetSessionByID("sess-del")
	if err != nil || !ok || deletedSession.RevokedAt == "" {
		t.Fatalf("delete user must revoke sessions in the same transaction, session=%+v ok=%v err=%v", deletedSession, ok, err)
	}
}
