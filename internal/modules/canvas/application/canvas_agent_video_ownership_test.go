package application

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	canvasmod "mfncanvas/internal/modules/canvas"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
)

func TestOpenCanvasVideoAnalysisURLEnforcesResourceOwnership(t *testing.T) {
	previousDataDir := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() { config.Cfg.DataDir = previousDataDir })
	store := database.OpenTestDB(t)
	owner := "video-owner-" + uuid.NewString()
	other := "video-other-" + uuid.NewString()
	resource := &storagedto.Resource{
		ID: uuid.NewString(), UserID: owner, Kind: "video", Status: storagedto.ResourceStatusReady,
		Provider: "local", MimeType: "video/mp4", Size: 4,
		ObjectKey: "users/" + owner + "/video/" + uuid.NewString() + ".mp4",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := storagesvc.PutLocalObject(resource.ObjectKey, []byte("data")); err != nil {
		t.Fatalf("put local object: %v", err)
	}
	if err := storagerepository.NewStore(store).CreateResource(resource); err != nil {
		t.Fatalf("create resource: %v", err)
	}
	t.Cleanup(func() {
		_ = storagesvc.DeleteLocalObject(resource.ObjectKey)
		_ = storagerepository.NewStore(store).DeleteResourceRow(resource.ID)
	})

	deps := VideoSourceDeps{OpenResourceByID: func(_ context.Context, db *gorm.DB, userID, resourceID string) (io.ReadCloser, error) {
		resource, err := storagerepository.NewStore(db).GetResourceForUser(userID, resourceID)
		if err != nil || resource.Status != storagedto.ResourceStatusReady {
			return nil, errors.New("resource unavailable")
		}
		stream, err := storagesvc.GetLocalObjectStream(resource.ObjectKey, "")
		if err != nil || stream.Body == nil {
			return nil, errors.New("open failed")
		}
		return stream.Body, nil
	}}
	rawURL := "/api/resources/" + resource.ID + "/file"
	stream, err := OpenCanvasVideoAnalysisURL(store, context.Background(), owner, rawURL, deps)
	if err != nil {
		t.Fatalf("owner open failed: %v", err)
	}
	body, err := io.ReadAll(stream)
	_ = stream.Close()
	if err != nil || string(body) != "data" {
		t.Fatalf("owner body=%q err=%v", string(body), err)
	}
	if _, err := OpenCanvasVideoAnalysisURL(store, context.Background(), other, rawURL, deps); !errors.Is(err, canvasmod.ErrCanvasVideoSourceUnavailable) {
		t.Fatalf("other user open err = %v, want canvasmod.ErrCanvasVideoSourceUnavailable", err)
	}
}
