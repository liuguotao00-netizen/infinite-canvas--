package handler

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net/http"
	"strconv"

	_ "image/png"
)

const convertibleSourceSize = int64(32 * 1024 * 1024)

func imageTranscodeEligible(mimeType string, size int64, targetFormat string) bool {
	if size <= 0 || size > convertibleSourceSize {
		return false
	}
	if targetFormat != "jpeg" {
		return false
	}
	return mimeType == "image/png" || mimeType == "image/webp"
}

func transcodeImageToJPEG(body io.Reader) ([]byte, error) {
	source, _, err := image.Decode(body)
	if err != nil {
		return nil, err
	}
	bounds := source.Bounds()
	canvas := image.NewRGBA(bounds)
	draw.Draw(canvas, bounds, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(canvas, bounds, source, bounds.Min, draw.Over)
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, canvas, &jpeg.Options{Quality: 92}); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func tryServeImageTranscoded(w http.ResponseWriter, body io.Reader, mimeType string, size int64, targetFormat string) bool {
	if !imageTranscodeEligible(mimeType, size, targetFormat) {
		return false
	}
	converted, err := transcodeImageToJPEG(body)
	if err != nil {
		return false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(converted)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(converted)
	return true
}
