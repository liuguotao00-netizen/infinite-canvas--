package handler

import (
	"testing"

	"mfncanvas/internal/model"
)

func TestCanvasProjectETagMatch(t *testing.T) {
	etag := canvasProjectResponseETag(model.CanvasProject{Revision: 3})
	if etag != `W/"canvas-3"` {
		t.Fatalf("etag = %s", etag)
	}
	if !ifNoneMatch(`"canvas-3"`, etag) || !ifNoneMatch(etag, etag) {
		t.Fatal("etag should match")
	}
}
