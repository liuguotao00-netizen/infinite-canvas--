package service

import (
	"testing"

	"mfncanvas/model"
)

func TestSyncChannelModelsForChannelNoopsWithoutID(t *testing.T) {
	if err := SyncChannelModelsForChannel(model.ModelChannel{Models: []string{"a"}}); err != nil {
		t.Fatalf("expected no-op without channel id, got %v", err)
	}
}
