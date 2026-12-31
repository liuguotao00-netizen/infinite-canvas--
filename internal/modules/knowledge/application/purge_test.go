package application

import (
	"context"
	"testing"
)

func TestPurgeUserKnowledgeTxRejectsNilTx(t *testing.T) {
	svc := New(nil)
	if err := svc.PurgeUserKnowledgeTx(context.Background(), nil, "u-1"); err == nil {
		t.Fatal("PurgeUserKnowledgeTx must reject nil tx")
	}
}
