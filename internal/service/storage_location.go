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

func storageLocationVendor(provider model.StorageProvider) string {
	return firstNonEmpty(provider.Vendor, provider.Type)
}

func upsertPlatformStorageLocation(provider model.StorageProvider) (*model.StorageLocation, error) {
	provider = normalizeStorageProvider(provider)
	if provider.Type == model.StorageProviderTypeLocal {
		return nil, nil
	}
	digest := storageLocationDigest(provider)
	vendor := storageLocationVendor(provider)
	location, err := repository.StorageLocationByDigest("platform", "", vendor, digest)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	encrypted, err := encryptStorageProviderSecrets(provider)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(encrypted)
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
	if provider.TestedAt != "" || provider.TestedDigest != "" {
		location.TestedDigest = provider.TestedDigest
		location.TestedAt = provider.TestedAt
	}
	location.Active = true
	location.UpdatedAt = now
	if err := repository.SaveStorageLocation(location); err != nil {
		return nil, err
	}
	return location, nil
}

func storageLocationTestState(provider model.StorageProvider) (testedAt string, testedDigest string, ok bool) {
	provider = normalizeStorageProvider(provider)
	if provider.Type != model.StorageProviderTypeS3 {
		return "", "", false
	}
	location, err := repository.StorageLocationByDigest("platform", "", storageLocationVendor(provider), storageLocationDigest(provider))
	if err != nil || location == nil || location.TestedAt == "" || location.TestedDigest == "" {
		return "", "", false
	}
	if location.TestedDigest != storageProviderTestDigest(provider) {
		return "", "", false
	}
	return location.TestedAt, location.TestedDigest, true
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
	provider = normalizeStorageProvider(provider)
	if provider.SecretError == "" {
		provider = decryptStorageProviderSecrets(provider)
	}
	return provider, storageProviderConfigured(provider) || provider.Type == model.StorageProviderTypeLocal
}

func syncPlatformStorageLocation(storage model.PrivateStorageSetting) error {
	for _, provider := range storage.Providers {
		if !provider.Enabled || !storageProviderConfigured(provider) {
			continue
		}
		if _, err := upsertPlatformStorageLocation(provider); err != nil {
			return err
		}
	}
	return nil
}
