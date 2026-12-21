package service

import (
	"context"
	"errors"
	"testing"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/database"
)

type fakeReferencesError struct{}

func (fakeReferencesError) ListReferences(string) ([]storagedto.StorageObjectRef, error) {
	return nil, errors.New("reference lookup failed")
}

func TestReleaseUnreferencedResourceEnqueuesOutbox(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "rel-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	stored, err := svc.UploadStorageObjectWithProvider(context.Background(), "a.txt", "text/plain", []byte("unique-release"))
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := svc.ReleaseUnreferencedResource(context.Background(), "rel-user", stored.ID)
	if err != nil || outcome != ResourceReleaseDeleted {
		t.Fatalf("outcome=%s err=%v", outcome, err)
	}
	if _, err := storagerepository.NewStore(store).GetResource(stored.ID); err == nil {
		t.Fatal("resource row should be soft-deleted")
	}
	var jobs int64
	if err := store.Model(&storagedto.ResourceDeletionJob{}).Where("resource_id = ?", stored.ID).Count(&jobs).Error; err != nil || jobs == 0 {
		t.Fatalf("deletion outbox jobs=%d err=%v", jobs, err)
	}
	again, err := svc.ReleaseUnreferencedResource(context.Background(), "rel-user", stored.ID)
	if err != nil || again != ResourceReleaseMissing {
		t.Fatalf("repeat outcome=%s err=%v", again, err)
	}
	var jobsAgain int64
	if err := store.Model(&storagedto.ResourceDeletionJob{}).Where("resource_id = ?", stored.ID).Count(&jobsAgain).Error; err != nil || jobsAgain != jobs {
		t.Fatalf("repeat cleanup changed jobs %d -> %d err=%v", jobs, jobsAgain, err)
	}
}

func TestReleaseUnreferencedResourceKeepsReferencedAndQueryFailure(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "keep-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	stored, err := svc.UploadStorageObjectWithProvider(context.Background(), "b.txt", "text/plain", []byte("keep-release"))
	if err != nil {
		t.Fatal(err)
	}
	blocked := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{}, Users: users,
		References: fakeReferences{refs: []storagedto.StorageObjectRef{{Kind: "画布项目", ID: "p1"}}},
		GoAsync:    func(fn func(context.Context)) { fn(context.Background()) },
	})
	outcome, err := blocked.ReleaseUnreferencedResource(context.Background(), "keep-user", stored.ID)
	if err != nil || outcome != ResourceReleaseRetained {
		t.Fatalf("referenced outcome=%s err=%v", outcome, err)
	}
	if _, err := storagerepository.NewStore(store).GetResource(stored.ID); err != nil {
		t.Fatalf("referenced resource deleted: %v", err)
	}

	failing := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{}, Users: users, References: fakeReferencesError{},
		GoAsync: func(fn func(context.Context)) { fn(context.Background()) },
	})
	if _, err := failing.ReleaseUnreferencedResource(context.Background(), "keep-user", stored.ID); err == nil {
		t.Fatal("query failure must not delete")
	}
	if _, err := storagerepository.NewStore(store).GetResource(stored.ID); err != nil {
		t.Fatalf("query failure deleted resource: %v", err)
	}
}
