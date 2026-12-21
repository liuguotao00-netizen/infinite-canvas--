package service

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	"testing"
)

func TestResourceDownloadName(t *testing.T) {
	if got := BuildResourceDownloadName(storagedto.Resource{ID: "res-1", ObjectKey: "users/u/image/a.png"}); got != "a.png" {
		t.Fatalf("download name = %q", got)
	}
	if got := BuildResourceDownloadName(storagedto.Resource{ID: "res-1"}); got != "res-1" {
		t.Fatalf("fallback download name = %q", got)
	}
}
