package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	generationdto "mfncanvas/internal/modules/generation/dto"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestUserOwnsVideoTaskIncludesCanvasVideo(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	tasks := []generationdto.Task{
		{ID: "t-video-1", UserID: "u-1", Type: "video", ProviderRequestID: "up-video-1", Status: taskstate.TaskStatusSucceeded},
		{ID: "t-canvas-video-1", UserID: "u-1", Type: "canvas_video", ProviderRequestID: "up-canvas-video-1", Status: taskstate.TaskStatusSucceeded},
		{ID: "t-image-1", UserID: "u-1", Type: "canvas_image", ProviderRequestID: "up-image-1", Status: taskstate.TaskStatusSucceeded},
		{ID: "t-other-user", UserID: "u-2", Type: "canvas_video", ProviderRequestID: "up-other-1", Status: taskstate.TaskStatusSucceeded},
	}
	for i := range tasks {
		if err := store.CreateTask(&tasks[i]); err != nil {
			t.Fatalf("create task %s: %v", tasks[i].ID, err)
		}
	}
	for _, tc := range []struct {
		name   string
		userID string
		id     string
		want   bool
	}{
		{"video by task id", "u-1", "t-video-1", true},
		{"video by provider id", "u-1", "up-video-1", true},
		{"canvas_video by task id", "u-1", "t-canvas-video-1", true},
		{"canvas_video by provider id", "u-1", "up-canvas-video-1", true},
		{"canvas_image rejected", "u-1", "t-image-1", false},
		{"other user rejected", "u-1", "t-other-user", false},
	} {
		got, err := store.UserOwnsVideoTask(tc.userID, tc.id)
		if err != nil {
			t.Fatalf("%s unexpected err: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s got=%v want=%v", tc.name, got, tc.want)
		}
	}
}
