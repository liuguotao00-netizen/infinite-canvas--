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

	"mfncanvas/internal/config"
)

// derivedKey 按用途域分离派生 AES-256 密钥，避免加密与签名共用同一密钥材料。
func derivedKey(domain string) []byte {
	source := strings.TrimSpace(config.Cfg.DataEncryptKey)
	if source == "" {
		source = "jwt:" + config.Cfg.JWTSecret
	}
	sum := sha256.Sum256([]byte(domain + "\x00" + source))
	return sum[:]
}

func key() []byte {
	return derivedKey("storage-secret-encrypt")
}

// SigningKey 返回公共资源 HMAC 签名专用密钥。
func SigningKey() []byte {
	return derivedKey("public-resource-sign")
}

// HMACHex 用独立的指纹密钥对 payload 做 HMAC-SHA256，返回十六进制。
func HMACHex(payload []byte) string {
	mac := hmac.New(sha256.New, derivedKey("fingerprint-hmac"))
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// Encrypt 使用 AES-GCM 加密，返回 base64(nonce + ciphertext)。
func Encrypt(plain string) (string, error) {
	block, err := aes.NewCipher(key())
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
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Decrypt 解密 Encrypt 生成的密文。
func Decrypt(encoded string) (string, error) {
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key())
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
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// MaskPhone 输出 138****8000 形式的脱敏手机号。
func MaskPhone(phone string) string {
	phone = strings.TrimSpace(phone)
	if len(phone) < 7 {
		return phone
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}
