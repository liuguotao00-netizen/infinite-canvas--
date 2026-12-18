package service

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/secret"
)

const encryptedSecretPrefix = "enc:v1:"

func encryptStorageSecret(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, encryptedSecretPrefix) {
		return value, nil
	}
	encrypted, err := secret.Encrypt(value)
	if err != nil {
		return "", errors.New("存储凭据加密失败，请检查加密密钥配置")
	}
	return encryptedSecretPrefix + encrypted, nil
}

func decryptStorageSecret(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, encryptedSecretPrefix) {
		return "", errors.New("存储凭据不是加密格式（旧明文不兼容），请重新填写并连接测试")
	}
	plain, err := secret.Decrypt(strings.TrimPrefix(value, encryptedSecretPrefix))
	if err != nil {
		return "", errors.New("存储凭据解密失败，请重新填写并连接测试")
	}
	return plain, nil
}

func encryptStorageProviderSecrets(provider model.StorageProvider) (model.StorageProvider, error) {
	if provider.SecretError != "" {
		return provider, nil
	}
	var err error
	if provider.SecretAccessKey, err = encryptStorageSecret(provider.SecretAccessKey); err != nil {
		return provider, err
	}
	if provider.SessionToken, err = encryptStorageSecret(provider.SessionToken); err != nil {
		return provider, err
	}
	return provider, nil
}

func decryptStorageProviderSecrets(provider model.StorageProvider) model.StorageProvider {
	secretKey, err := decryptStorageSecret(provider.SecretAccessKey)
	if err != nil {
		provider.SecretError = err.Error()
	} else {
		provider.SecretAccessKey = secretKey
	}
	sessionToken, tokenErr := decryptStorageSecret(provider.SessionToken)
	if tokenErr != nil {
		if provider.SecretError == "" {
			provider.SecretError = tokenErr.Error()
		}
	} else {
		provider.SessionToken = sessionToken
	}
	return provider
}

func encryptStorageSettings(settings model.Settings) (model.Settings, error) {
	if len(settings.Private.Storage.Providers) == 0 {
		return settings, nil
	}
	providers := make([]model.StorageProvider, len(settings.Private.Storage.Providers))
	for i, provider := range settings.Private.Storage.Providers {
		encrypted, err := encryptStorageProviderSecrets(provider)
		if err != nil {
			return settings, err
		}
		providers[i] = encrypted
	}
	settings.Private.Storage.Providers = providers
	return settings, nil
}

// saveSettings 统一在持久化边界加密存储凭据。
func saveSettings(settings model.Settings, current string) (model.Settings, error) {
	encrypted, err := encryptStorageSettings(settings)
	if err != nil {
		return model.Settings{}, err
	}
	return repository.SaveSettings(encrypted, current)
}
