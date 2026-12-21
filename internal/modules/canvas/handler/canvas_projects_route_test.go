package canvas

import (
	"testing"
)

func TestCanvasProjectETagMatch(t *testing.T) {
	etag := canvasProjectResponseETag(CanvasProject{Revision: 3})
	if etag != `W/"canvas-3"` {
		t.Fatalf("etag = %s", etag)
	}
	if !ifNoneMatch(`"canvas-3"`, etag) || !ifNoneMatch(etag, etag) {
		t.Fatal("etag should match")
	}
}
