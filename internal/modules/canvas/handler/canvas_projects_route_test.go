package canvas

import (
	"testing"

	canvasdto "mfncanvas/internal/modules/canvas/dto"
)

func TestCanvasProjectETagMatch(t *testing.T) {
	etag := canvasProjectResponseETag(canvasdto.CanvasProject{Revision: 3})
	if etag != `W/"canvas-3"` {
		t.Fatalf("etag = %s", etag)
	}
	if !ifNoneMatch(`"canvas-3"`, etag) || !ifNoneMatch(etag, etag) {
		t.Fatal("etag should match")
	}
}
