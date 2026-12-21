package service

import (
	storagedto "mfncanvas/internal/modules/storage/dto"

	"math"

	"strings"
	"time"
)

const ResourceDeletionLease = 2 * time.Minute

const AdminResourceDeleteBatchLimit = 100

func ResourceDeletionRetryDelay(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	seconds := math.Min(math.Pow(2, float64(attempts)), 300)
	return time.Duration(seconds) * time.Second
}

func ResourceStorageIdentity(resource storagedto.Resource) string {
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	if provider == "" || provider == "local-disk" {
		provider = "local"
	}
	return strings.Join([]string{provider, strings.TrimSpace(resource.Endpoint), strings.TrimSpace(resource.Bucket), strings.TrimSpace(resource.ObjectKey)}, "\x00")
}
