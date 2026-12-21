package service

import (
	"bytes"
	"image"
	"image/png"
	storagesvc "mfncanvas/internal/modules/storage/service"

	"testing"
)

func TestImageDimensionsFromPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	width, height := storagesvc.ImageDimensions(buf.Bytes())
	if width != 64 || height != 48 {
		t.Fatalf("got %dx%d", width, height)
	}
}
