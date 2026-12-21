package storage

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
