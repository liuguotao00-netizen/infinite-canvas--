package service

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"
)

func TestListRecoverablePreparedWorkflowTasksRequiresBridgeProjection(t *testing.T) {
	store := testdb.OpenTestDB(t)
	if _, err := ListRecoverablePreparedWorkflowTasks(store, nil, time.Now(), nil, 20); err == nil {
		t.Fatal("missing bridge projection must fail")
	}
}
