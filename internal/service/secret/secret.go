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

// key 返回 AES-256 密钥。未配置 DATA_ENCRYPT_KEY 时用 JWT_SECRET 派生。
func key() []byte {
	source := strings.TrimSpace(config.Cfg.DataEncryptKey)
	if source == "" {
		source = "jwt:" + config.Cfg.JWTSecret
	}
	sum := sha256.Sum256([]byte(source))
	return sum[:]
}

// SigningKey 返回与 Encrypt 相同的派生密钥，供公共资源 HMAC 签名使用。
func SigningKey() []byte {
	return key()
}

// HMACHex 用与 Encrypt 相同的密钥对 payload 做 HMAC-SHA256，返回十六进制。
// 渠道连接指纹必须可重复计算，不能用带随机 nonce 的 Encrypt。
func HMACHex(payload []byte) string {
	mac := hmac.New(sha256.New, key())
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
