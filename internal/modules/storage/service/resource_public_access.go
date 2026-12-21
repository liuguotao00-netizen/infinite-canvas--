package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"

	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
	"strconv"
	"strings"
	"time"
)

const PublicResourceVariantOriginal = "original"

// signPublicResource 签发公共资源访问签名（HMAC over id\nvariant\nexpires）；密钥未配置时返回空串。
func SignPublicResource(resourceID, variant, expires string) string {
	key, err := secret.SignKey("public-resource-sign")
	if err != nil || len(key) == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(resourceID + "\n" + variant + "\n" + expires))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func VerifyPublicResourceSignature(resourceID, variant, expires, signature string) error {
	signature = strings.TrimSpace(signature)
	expires = strings.TrimSpace(expires)
	if signature == "" || expires == "" {
		return kernel.Forbidden("匿名下载链接无效")
	}
	for _, char := range expires {
		if char < '0' || char > '9' {
			return kernel.Forbidden("匿名下载链接无效")
		}
	}
	expiresAt, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || time.Now().UTC().Unix() > expiresAt {
		return kernel.Forbidden("匿名下载链接已过期")
	}
	expected := SignPublicResource(resourceID, variant, expires)
	if expected == "" || !hmac.Equal([]byte(expected), []byte(signature)) {
		return kernel.Forbidden("匿名下载链接无效")
	}
	return nil
}
