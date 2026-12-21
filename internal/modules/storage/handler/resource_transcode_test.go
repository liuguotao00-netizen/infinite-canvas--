package storage

import "testing"

func TestImageTranscodeEligible(t *testing.T) {
	if !imageTranscodeEligible("image/png", 1024, "jpeg") {
		t.Fatal("png jpeg should be eligible")
	}
	if imageTranscodeEligible("image/jpeg", 1024, "jpeg") {
		t.Fatal("already jpeg should skip")
	}
	if imageTranscodeEligible("image/png", convertibleSourceSize+1, "jpeg") {
		t.Fatal("oversize should skip")
	}
	if imageTranscodeEligible("image/png", 1024, "webp") {
		t.Fatal("webp target is frontend-only")
	}
}
