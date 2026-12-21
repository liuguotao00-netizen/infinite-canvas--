package application

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestCanvasOwnerKeyFromContext(t *testing.T) {
	key, err := CanvasOwnerKeyFromContext(context.Background(), func(context.Context) (string, bool) { return "user-1", true })
	if err != nil || key != "user-1" {
		t.Fatalf("key=%q err=%v", key, err)
	}
	if _, err := CanvasOwnerKeyFromContext(context.Background(), func(context.Context) (string, bool) { return "", false }); err == nil {
		t.Fatal("expected login required error")
	}
	if _, err := CanvasOwnerKeyFromContext(context.Background(), nil); err == nil {
		t.Fatal("expected login required error for nil resolver")
	}
}

func TestOpenCanvasVideoAnalysisURLResourceOwnershipAndURL(t *testing.T) {
	store := (*gorm.DB)(nil)
	// 资源引用必须由端口校验归属；归属失败映射为来源不可用。
	if _, err := OpenCanvasVideoAnalysisURL(store, context.Background(), "owner", "/api/resources/res-1/file", VideoSourceDeps{
		ReadyResource: func(userID, resourceID string) (VideoSourceResource, error) {
			if userID != "owner" || resourceID != "res-1" {
				return VideoSourceResource{}, errors.New("not found")
			}
			return VideoSourceResource{ID: resourceID}, nil
		},
		OpenResource: func(context.Context, *gorm.DB, VideoSourceResource) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("video")), nil
		},
	}); err != nil {
		t.Fatalf("own resource rejected: %v", err)
	}
	if _, err := OpenCanvasVideoAnalysisURL(store, context.Background(), "other", "/api/resources/res-1/file", VideoSourceDeps{
		ReadyResource: func(userID, resourceID string) (VideoSourceResource, error) {
			return VideoSourceResource{}, errors.New("not found")
		},
	}); err == nil || !strings.Contains(err.Error(), "无法直接读取") {
		t.Fatalf("foreign resource err=%v", err)
	}
	if _, err := OpenCanvasVideoAnalysisURL(store, context.Background(), "owner", "ftp://example.com/a.mp4", VideoSourceDeps{}); err == nil {
		t.Fatal("expected invalid scheme error")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("video-bytes"))
	}))
	defer server.Close()
	body, err := OpenCanvasVideoAnalysisURL(store, context.Background(), "owner", server.URL, VideoSourceDeps{
		SafeProxyHTTPClient: server.Client,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, _ := io.ReadAll(body)
	if string(data) != "video-bytes" {
		t.Fatalf("body=%q", data)
	}
}
