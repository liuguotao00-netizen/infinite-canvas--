package repository

import (
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service/secret"
)

const encryptedStorageSecretPrefix = "enc:v1:"

func decryptStoredStorageSecret(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, encryptedStorageSecretPrefix) {
		return "", ErrLegacyStorageSecret
	}
	plain, err := secret.Decrypt(strings.TrimPrefix(value, encryptedStorageSecretPrefix))
	if err != nil {
		return "", ErrBrokenStorageSecret
	}
	return plain, nil
}

var (
	ErrLegacyStorageSecret = repositoryError("存储凭据不是加密格式（旧明文不兼容），请重新填写并连接测试")
	ErrBrokenStorageSecret = repositoryError("存储凭据解密失败，请重新填写并连接测试")
)

type repositoryError string

func (e repositoryError) Error() string { return string(e) }

func decryptStoredStorageProviders(providers []model.StorageProvider) []model.StorageProvider {
	for i := range providers {
		provider := &providers[i]
		if plain, err := decryptStoredStorageSecret(provider.SecretAccessKey); err != nil {
			provider.SecretError = err.Error()
		} else {
			provider.SecretAccessKey = plain
		}
		if plain, err := decryptStoredStorageSecret(provider.SessionToken); err != nil {
			if provider.SecretError == "" {
				provider.SecretError = err.Error()
			}
		} else {
			provider.SessionToken = plain
		}
	}
	return providers
}
