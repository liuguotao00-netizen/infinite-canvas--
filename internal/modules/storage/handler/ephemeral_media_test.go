package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
)

func TestPublicEphemeralMediaHandlerGetAndHead(t *testing.T) {
	closed := false
	endpoints := Endpoints{
		ResourceUseCases: ResourceUseCases{
			OpenPublicEphemeralMedia: func(_ context.Context, dateStr, fileName, expiresRaw, signature string) (storagesvc.SystemObjectStream, error) {
				if signature != "valid-sig" {
					return storagesvc.SystemObjectStream{}, kernel.Forbidden("签名无效")
				}
				return storagesvc.SystemObjectStream{
					Body: closingReader{
						Reader: strings.NewReader("png-bytes"),
						onClose: func() {
							closed = true
						},
					},
					MimeType: "image/png",
					Size:     9,
				}, nil
			},
		},
	}

	// GET 成功
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/public/ephemeral-media/2026-06-10/abc.png?expires=9999999999&signature=valid-sig", nil)
	endpoints.PublicEphemeralMedia(rec, req, "2026-06-10", "abc.png")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected headers: %+v", rec.Header())
	}
	if rec.Body.String() != "png-bytes" || !closed {
		t.Fatalf("unexpected body=%q closed=%v", rec.Body.String(), closed)
	}

	// HEAD 不写正文但关闭流
	closed = false
	headRec := httptest.NewRecorder()
	headReq := httptest.NewRequest(http.MethodHead, "/api/public/ephemeral-media/2026-06-10/abc.png?expires=9999999999&signature=valid-sig", nil)
	endpoints.PublicEphemeralMedia(headRec, headReq, "2026-06-10", "abc.png")
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 || !closed {
		t.Fatalf("HEAD status=%d bodyLen=%d closed=%v", headRec.Code, headRec.Body.Len(), closed)
	}

	// 签名非法返回 403
	badRec := httptest.NewRecorder()
	badReq := httptest.NewRequest(http.MethodGet, "/api/public/ephemeral-media/2026-06-10/abc.png?expires=9999999999&signature=bad", nil)
	endpoints.PublicEphemeralMedia(badRec, badReq, "2026-06-10", "abc.png")
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("invalid sig status = %d, want 403", badRec.Code)
	}
}

type closingReader struct {
	io.Reader
	onClose func()
}

func (c closingReader) Close() error {
	if c.onClose != nil {
		c.onClose()
	}
	return nil
}
