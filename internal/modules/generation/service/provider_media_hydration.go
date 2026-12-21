package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"net/http"
	"strings"
)

// 生成输入媒体的准备：把 resource: 引用换成供应商可读的 PurposeProvider 签名 URL 或 data URL。
// 遮罩强制走字节。看图压缩仍未接入。

type ProviderMediaHydrationPolicy struct {
	ForceBase64       bool
	ExplicitTransport string
	RequireURL        bool
	PreferURL         bool
	ImageOnly         bool
	MaxBytes          int64
}

type GenerationMediaObject struct {
	ID            string
	OwnerID       string
	MimeType      string
	Size          int64
	Width         int
	Height        int
	DurationMs    int64
	Ready         bool
	ObjectStorage bool
}

// generationMediaOps 封装媒体读取依赖，由调用方显式传入，测试可直接注入替身，
// 不再使用包级可变钩子或全局锁。
type GenerationMediaOps struct {
	Load      func(userID, resourceID string) (GenerationMediaObject, error)
	Open      func(ctx context.Context, object GenerationMediaObject) (io.ReadCloser, error)
	ByteLimit func() (int64, error)
}

func ReferenceMediaPolicy(policy ProviderMediaHydrationPolicy, mode string, hasMask bool) (ProviderMediaHydrationPolicy, error) {
	switch mode {
	case "url":
		if hasMask {
			return policy, errors.New("带遮罩的图片编辑需要文件素材，请将图片发送方式设为协议默认")
		}
		policy.RequireURL = true
		policy.PreferURL = true
		policy.ExplicitTransport = "url"
	case "base64":
		if policy.RequireURL {
			return policy, errors.New("当前协议要求公网素材 URL，不能使用 Base64；请改为 URL 或协议默认")
		}
		policy.PreferURL = false
		policy.ForceBase64 = true
		policy.ExplicitTransport = "base64"
	case "":
	default:
		return policy, fmt.Errorf("无效的参考素材发送方式")
	}
	return policy, nil
}

func GenerationMediaResourceID(storageKey string) (string, bool) {
	storageKey = strings.TrimSpace(storageKey)
	if strings.HasPrefix(storageKey, "resource:") {
		id := strings.TrimSpace(strings.TrimPrefix(storageKey, "resource:"))
		return id, id != ""
	}
	return "", false
}

func NormalizedMediaMimeType(declared string, data []byte) string {
	declared = strings.TrimSpace(strings.Split(declared, ";")[0])
	if declared != "" && declared != "application/octet-stream" {
		return declared
	}
	detected := strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0])
	if detected == "" {
		return "application/octet-stream"
	}
	return detected
}

func MediaDataURL(mimeType string, data []byte) string {
	mimeType = strings.TrimSpace(mimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
}
