package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	kernel "mfncanvas/internal/platform/kernel"
)

type failingSettingsGateway struct{}

func (failingSettingsGateway) LoadRuntimePolicy(*gorm.DB) (storagedto.RuntimePolicy, error) {
	return storagedto.RuntimePolicy{}, errors.New("settings unavailable")
}

func TestRuntimePolicyFailureIsExplicit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := NewService(store, ServiceDeps{Settings: failingSettingsGateway{}})
	if _, err := svc.MaxUploadFileBytes(); err == nil {
		t.Fatal("MaxUploadFileBytes must not fall back to default policy")
	}
	if _, err := svc.PublicStorageConfig(); err == nil {
		t.Fatal("PublicStorageConfig must propagate runtime policy error")
	}
	if _, err := svc.ComputeAccountFileStorageUsage("u1", time.Now(), false); err == nil {
		t.Fatal("quota usage must propagate runtime policy error")
	}
	unconfigured := NewService(store, ServiceDeps{})
	if err := unconfigured.AdmitMediaTaskCreate("u1", 1024); err == nil {
		t.Fatal("missing settings gateway must error instead of using defaults")
	}
}

func TestBuildResourceAccessFailureKeepsCodeAndReason(t *testing.T) {
	appErr := kernel.NewBusinessError(kernel.ReasonUploadFileTooLarge, "文件过大")
	failure := BuildResourceAccessFailure(appErr)
	if failure.Code != http.StatusRequestEntityTooLarge || failure.Reason != "upload_file_too_large" || failure.Message != "文件过大" {
		t.Fatalf("failure = %+v", failure)
	}
	unknown := BuildResourceAccessFailure(errors.New("db down"))
	if unknown.Code != kernel.CodeInternal || unknown.Reason != string(kernel.ReasonResourceAccessFailed) || unknown.Message == "" {
		t.Fatalf("unknown failure = %+v", unknown)
	}
}
