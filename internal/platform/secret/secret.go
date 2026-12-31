// Package secret 集中提供对称加密与域分离 HMAC 原语。
// 业务层只能通过本包处理凭据密文与签名，避免在各 repository/service 重复实现加解密。
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"mfncanvas/internal/platform/config"
)

// CipherPrefix 标识当前密文格式版本，轮换密钥或算法时通过新前缀区分，不兼容旧格式。
const CipherPrefix = "enc:v1:"

// 领域分隔常量：同一 DATA_ENCRYPT_KEY 下按业务域派生独立密钥与 AAD。
const (
	DomainStorageProviderSecret      = "storage-provider-secret"
	DomainPaymentPluginConfig        = "payment-plugin-config"
	DomainPaymentNotificationPayload = "payment-notify-payload"
	DomainAuthSmsPhone               = "auth-sms-phone"
	DomainAuthSmsSecret              = "auth-sms-secret"
	DomainCanvasShareToken           = "canvas-share-token"
	DomainGenerationMediaRecovery    = "generation-media-recovery"
	DomainBillingRedeemCodes         = "billing-redeem-codes"
	DomainChannelAPIKey              = "channel-api-key"
	DomainChannelUploadAPIKey        = "channel-upload-api-key"
	DomainGenerationModerationAPIKey = "generation-moderation-api-key"
)

const domainAADPrefix = "mfncanvas:v1:"

func keyMaterial() (string, error) {
	source := strings.TrimSpace(config.Cfg.DataEncryptKey)
	if source == "" {
		return "", errors.New("DATA_ENCRYPT_KEY 未配置，拒绝处理密文")
	}
	return source, nil
}

// SignKey 按用途域分离派生 32 字节签名密钥。
func SignKey(domain string) ([]byte, error) {
	material, err := keyMaterial()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte("sign:" + domain + "\x00" + material))
	return sum[:], nil
}

// HMAC 用指定用途域对 payload 做 HMAC-SHA256，返回十六进制字符串。
func HMAC(domain string, payload []byte) (string, error) {
	key, err := SignKey(domain)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func encryptKey(domain string) ([]byte, error) {
	material, err := keyMaterial()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte("encrypt:" + domain + "\x00" + material))
	return sum[:], nil
}

func domainAAD(domain string) []byte {
	return []byte(domainAADPrefix + domain)
}

// EncryptFor 使用 AES-GCM 按业务域派生密钥+AAD 加密，返回 enc:v1: 前缀密文。
func EncryptFor(domain string, plain string) (string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return "", errors.New("加密业务域不能为空")
	}
	key, err := encryptKey(domain)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), domainAAD(domain))
	return CipherPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// DecryptFor 解密当前格式密文；非 enc:v1: 前缀、域不匹配或 AAD 不符一律拒绝。
func DecryptFor(domain string, encoded string) (string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return "", errors.New("加密业务域不能为空")
	}
	encoded = strings.TrimSpace(encoded)
	if !strings.HasPrefix(encoded, CipherPrefix) {
		return "", errors.New("不支持的密文格式")
	}
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(encoded, CipherPrefix))
	if err != nil {
		return "", err
	}
	key, err := encryptKey(domain)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("密文长度无效")
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], domainAAD(domain))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
