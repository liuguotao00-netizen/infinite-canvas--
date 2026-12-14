package service

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"mfncanvas/internal/model"
)

func storageConnectionLocationDigest(provider model.StorageProvider) string {
	provider = normalizeStorageProvider(provider)
	payload := strings.Join([]string{
		provider.Vendor,
		provider.Type,
		provider.S3Preset,
		provider.Endpoint,
		provider.Region,
		provider.Bucket,
		boolString(provider.BucketInHost),
		boolString(provider.PathStyle),
		strings.Trim(strings.TrimSpace(provider.PathPrefix), "/"),
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func storageProviderTestDigest(provider model.StorageProvider) string {
	provider = normalizeStorageProvider(provider)
	payload := strings.Join([]string{
		storageConnectionLocationDigest(provider),
		provider.AccessKeyID,
		provider.SecretAccessKey,
		provider.SessionToken,
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func storageProviderTestMatches(provider model.StorageProvider) bool {
	digest := strings.TrimSpace(provider.TestedDigest)
	testedAt := strings.TrimSpace(provider.TestedAt)
	if digest == "" || testedAt == "" {
		return false
	}
	return digest == storageProviderTestDigest(provider)
}

func boolString(value bool) string {
	if value {
		return "1"
	}
	return "0"
}