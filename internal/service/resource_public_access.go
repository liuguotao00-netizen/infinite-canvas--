package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/secret"
)

const publicResourceVariantOriginal = "original"

// signPublicResource 签发公共资源访问签名（影策同构：HMAC over id\\nvariant\\nexpires）。
func signPublicResource(resourceID, variant, expires string) string {
	mac := hmac.New(sha256.New, secret.SigningKey())
	_, _ = mac.Write([]byte(resourceID + "\n" + variant + "\n" + expires))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func verifyPublicResourceSignature(resourceID, variant, expires, signature string) error {
	signature = strings.TrimSpace(signature)
	expires = strings.TrimSpace(expires)
	if signature == "" || expires == "" {
		return errors.New("匿名下载链接无效")
	}
	for _, char := range expires {
		if char < '0' || char > '9' {
			return errors.New("匿名下载链接无效")
		}
	}
	expiresAt, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || time.Now().UTC().Unix() > expiresAt {
		return errors.New("匿名下载链接已过期")
	}
	expected := signPublicResource(resourceID, variant, expires)
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return errors.New("匿名下载链接无效")
	}
	return nil
}

func providerAccessURLTTL() time.Duration {
	seconds := requireRuntimePolicy().Storage.ProviderAccessURLTTLSeconds
	if seconds < 300 {
		seconds = DefaultRuntimePolicy().Storage.ProviderAccessURLTTLSeconds
	}
	return time.Duration(seconds) * time.Second
}

func publicResourceBaseURL() (*url.URL, error) {
	raw := strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL"))
	if raw == "" {
		if settings, err := repository.GetSettings(); err == nil {
			raw = strings.TrimSpace(settings.Private.Storage.ServerPublicBaseURL)
		}
	}
	if raw == "" {
		return nil, errors.New("服务器尚未配置公网访问地址（CANVAS_PUBLIC_BASE_URL 或 serverPublicBaseUrl）")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("公网访问地址无效")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return parsed, nil
}

// SignedProviderResourceURL 为供应商签发绝对 URL（PurposeProvider）。
func SignedProviderResourceURL(resourceID string) (string, error) {
	expires := strconv.FormatInt(time.Now().UTC().Add(providerAccessURLTTL()).Unix(), 10)
	signature := signPublicResource(resourceID, publicResourceVariantOriginal, expires)
	rel := &url.URL{Path: "/api/public/resources/" + url.PathEscape(resourceID) + "/file"}
	q := rel.Query()
	q.Set("expires", expires)
	q.Set("signature", signature)
	q.Set("variant", publicResourceVariantOriginal)
	rel.RawQuery = q.Encode()
	base, err := publicResourceBaseURL()
	if err != nil {
		return "", err
	}
	return base.ResolveReference(rel).String(), nil
}

// GetPublicReadyResource 校验签名后返回就绪资源。
func GetPublicReadyResource(id, expires, signature, variant string) (model.Resource, error) {
	variant = strings.TrimSpace(variant)
	if variant == "" {
		variant = publicResourceVariantOriginal
	}
	if err := verifyPublicResourceSignature(id, variant, expires, signature); err != nil {
		return model.Resource{}, err
	}
	resource, err := repository.GetResource(id)
	if err != nil {
		return model.Resource{}, err
	}
	if resource.Status != model.ResourceStatusReady {
		return model.Resource{}, fmt.Errorf("资源尚未就绪")
	}
	return resource, nil
}
