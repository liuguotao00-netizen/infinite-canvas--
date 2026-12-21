package service

import (
	"errors"
	generationservice "mfncanvas/internal/modules/generation/service"
	"testing"
	"time"
)

func TestClassifyDeclarativeSubmitHoldsDetachedPending(t *testing.T) {
	hold, err := generationservice.ClassifyDeclarativeSubmit(nil, generationservice.ProviderStatePendingError{
		TaskID: "up-1", Stage: "候车", Detached: true, PollDelay: time.Minute,
	}, "image")
	if err != nil || !hold.Hold || hold.UpstreamTaskID != "up-1" || hold.PollDelay != time.Minute || hold.Stage != "候车" {
		t.Fatalf("hold=%+v err=%v", hold, err)
	}
}

func TestClassifyDeclarativeSubmitIgnoresInlinePollDelay(t *testing.T) {
	hold, err := generationservice.ClassifyDeclarativeSubmit(nil, generationservice.ProviderStatePendingError{
		TaskID: "up-audio", PollDelay: 2 * time.Second,
	}, "audio")
	if err != nil || !hold.Hold || hold.UpstreamTaskID != "up-audio" || hold.PollDelay != 0 {
		t.Fatalf("hold=%+v err=%v", hold, err)
	}
}

func TestClassifyDeclarativeSubmitHoldsTaskIDWithoutMedia(t *testing.T) {
	hold, err := generationservice.ClassifyDeclarativeSubmit(map[string]interface{}{
		"taskId": "up-2", "status": "pending", "stage": "排队",
	}, nil, "image")
	if err != nil || !hold.Hold || hold.UpstreamTaskID != "up-2" || hold.Stage != "排队" || hold.PollDelay != 0 {
		t.Fatalf("hold=%+v err=%v", hold, err)
	}
}

func TestClassifyDeclarativeSubmitAppliesReadyMedia(t *testing.T) {
	imageHold, err := generationservice.ClassifyDeclarativeSubmit(map[string]interface{}{
		"taskId": "up-3",
		"images": []interface{}{map[string]interface{}{"url": "https://example.com/a.png"}},
	}, nil, "image")
	if err != nil || imageHold.Hold || imageHold.UpstreamTaskID != "up-3" {
		t.Fatalf("image hold=%+v err=%v", imageHold, err)
	}
	audioHold, err := generationservice.ClassifyDeclarativeSubmit(map[string]interface{}{
		"audio": map[string]interface{}{"url": "https://example.com/a.mp3"},
	}, nil, "audio")
	if err != nil || audioHold.Hold {
		t.Fatalf("audio hold=%+v err=%v", audioHold, err)
	}
}

func TestClassifyDeclarativeSubmitRejectsHardFailure(t *testing.T) {
	if _, err := generationservice.ClassifyDeclarativeSubmit(nil, errors.New("上游任务失败"), "image"); err == nil {
		t.Fatal("expected submit error")
	}
	if _, err := generationservice.ClassifyDeclarativeSubmit(nil, generationservice.ProviderStatePendingError{Detached: true, PollDelay: time.Minute}, "audio"); err == nil {
		t.Fatal("pending without task id should fail")
	}
	if _, err := generationservice.ClassifyDeclarativeSubmit(map[string]interface{}{"status": "pending"}, nil, "image"); err == nil {
		t.Fatal("missing task id should fail")
	}
}

func TestDeclarativePendingDelayOnlyWhenDetached(t *testing.T) {
	if got := generationservice.DeclarativePendingDelay(generationservice.ProviderStatePendingError{Detached: true, PollDelay: time.Minute}); got != time.Minute {
		t.Fatalf("detached delay=%s", got)
	}
	if got := generationservice.DeclarativePendingDelay(generationservice.ProviderStatePendingError{PollDelay: time.Minute}); got != 0 {
		t.Fatalf("inline delay=%s", got)
	}
}
