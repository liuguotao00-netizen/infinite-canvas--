package service

import (
	"testing"
	"time"

	"mfncanvas/internal/platform/database"
)

func TestListRecoverablePreparedWorkflowTasksRequiresBridgeProjection(t *testing.T) {
	store := database.OpenTestDB(t)
	if _, err := ListRecoverablePreparedWorkflowTasks(store, nil, time.Now(), nil, 20); err == nil {
		t.Fatal("missing bridge projection must fail")
	}
}
