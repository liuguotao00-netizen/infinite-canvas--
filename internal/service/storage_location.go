package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"gorm.io/gorm"
)

func storageLocationDigest(provider model.StorageProvider) string {
	provider = normalizeStorageProvider(provider)
	payload := strings.Join([]string{
		firstNonEmpty(provider.Vendor, provider.Type),
		provider.Endpoint,
		provider.Bucket,
		provider.Region,
		strconv.FormatBool(provider.PathStyle),
		provider.PathPrefix,
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func storageTestDigest(provider model.StorageProvider) string {
	payload := strings.Join([]string{
		storageLocationDigest(provider),
		provider.AccessKeyID,
		provider.SecretAccessKey,
		provider.SessionToken,
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func upsertPlatformStorageLocation(provider model.StorageProvider) (*model.StorageLocation, error) {
	provider = normalizeStorageProvider(provider)
	if provider.Type == model.StorageProviderTypeLocal {
		return nil, nil
	}
	digest := storageLocationDigest(provider)
	vendor := firstNonEmpty(provider.Vendor, provider.Type)
	location, err := repository.StorageLocationByDigest("platform", "", vendor, digest)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	encoded, err := json.Marshal(provider)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if location == nil {
		location = &model.StorageLocation{
			ID: newID("sloc"), Scope: "platform", OwnerID: "", Provider: vendor,
			LocationDigest: digest, ValueJSON: string(encoded), Active: true,
			TestedDigest: provider.TestedDigest, TestedAt: provider.TestedAt,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := repository.CreateStorageLocation(location); err != nil {
			return nil, err
		}
		return location, nil
	}
	location.ValueJSON = string(encoded)
	location.TestedDigest = provider.TestedDigest
	location.TestedAt = provider.TestedAt
	location.Active = true
	location.UpdatedAt = now
	if err := repository.SaveStorageLocation(location); err != nil {
		return nil, err
	}
	return location, nil
}

func providerFromLocationID(id string) (model.StorageProvider, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.StorageProvider{}, false
	}
	location, err := repository.GetStorageLocation(id)
	if err != nil {
		return model.StorageProvider{}, false
	}
	var provider model.StorageProvider
	if err := json.Unmarshal([]byte(location.ValueJSON), &provider); err != nil {
		return model.StorageProvider{}, false
	}
	return normalizeStorageProvider(provider), storageProviderConfigured(provider) || provider.Type == model.StorageProviderTypeLocal
}

func resolveProviderForObject(object model.StorageObject, providers []model.StorageProvider) (model.StorageProvider, bool) {
	if provider, ok := providerFromLocationID(object.LocationID); ok {
		return provider, true
	}
	return findStorageProviderForObject(object, providers)
}

func syncPlatformStorageLocation(storage model.PrivateStorageSetting) {
	for _, provider := range storage.Providers {
		if !provider.Enabled || !storageProviderConfigured(provider) {
			continue
		}
		_, _ = upsertPlatformStorageLocation(provider)
	}
}

func storageObjectKind(mimeType string) string {
	mimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	default:
		return "file"
	}
}
