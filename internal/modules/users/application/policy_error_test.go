package application

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
)

func TestAdmitStructuredAndCountsPropagatesPolicyError(t *testing.T) {
	svc := New(nil, Deps{
		Storage: storageMod.NewRuntime(),
		RuntimePolicy: func(*gorm.DB) (settingssvc.RuntimeResourcePolicy, error) {
			return settingssvc.RuntimeResourcePolicy{}, errors.New("policy unavailable")
		},
	})
	err := svc.AdmitStructuredAndCounts(nil, "u1", 1, 1)
	if err == nil || !strings.Contains(err.Error(), "policy unavailable") {
		t.Fatalf("err=%v", err)
	}
}
