package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/storage"
	assets "mfncanvas/internal/shared/assets"
)

func TestResourceFileHeadUsesLightweightHeadUseCase(t *testing.T) {
	headCalled := 0
	openCalled := 0
	resource := storagedto.Resource{
		ID: "res-head-1", UserID: "u1", Provider: "s3", ObjectKey: "obj/a.png",
		MimeType: "image/png", Size: 100, Status: storagedto.ResourceStatusReady,
	}
	endpoints := Endpoints{
		DownloadName: func(storagedto.Resource) string { return "a.png" },
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u1", Role: "user"}, true
		},
		ResourceUseCases: ResourceUseCases{
			GetReadyResource: func(context.Context, string, string) (storagedto.Resource, error) {
				return resource, nil
			},
			ResolveResourceFileAccessWithName: func(storagedto.Resource, bool, bool, string, string) (*assets.ResourceAccess, error) {
				return &assets.ResourceAccess{Delivery: "proxy", ActualVariant: "original"}, nil
			},
			OpenResourceFile: func(context.Context, storagedto.Resource, string, string) (storage.ObjectStream, error) {
				openCalled++
				t.Fatal("HEAD request must not invoke full OpenResourceFile")
				return storage.ObjectStream{}, nil
			},
			HeadResourceFile: func(_ context.Context, _ storagedto.Resource, _ string, rangeHeader string) (storage.ObjectStream, error) {
				headCalled++
				if rangeHeader == "bytes=0-9" {
					return storage.ObjectStream{
						Body: http.NoBody, StatusCode: http.StatusPartialContent,
						ContentLength: 10, ContentRange: "bytes 0-9/100", AcceptRanges: "bytes", MimeType: "image/png",
					}, nil
				}
				return storage.ObjectStream{
					Body: http.NoBody, StatusCode: http.StatusOK,
					ContentLength: 100, AcceptRanges: "bytes", MimeType: "image/png",
				}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodHead, "/api/resources/res-head-1/file", nil)
	req.Header.Set("Range", "bytes=0-9")
	rec := httptest.NewRecorder()
	endpoints.ResourceFile(rec, req, resource.ID)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Length") != "10" || rec.Header().Get("Content-Range") != "bytes 0-9/100" {
		t.Fatalf("headers=%v", rec.Header())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD response must not write body, len=%d", rec.Body.Len())
	}
	if headCalled != 1 || openCalled != 0 {
		t.Fatalf("headCalled=%d openCalled=%d", headCalled, openCalled)
	}
}
