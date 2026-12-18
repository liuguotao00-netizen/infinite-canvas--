package service

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/assets"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/storage"
)

type ResourceAccessRequest = assets.AccessRequest

const ResourceAccessDeliveryOrigin = assets.DeliveryOrigin

type ResourceAccessFailure struct {
	Code    int    `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"msg"`
}

type ResourceAccessResult struct {
	ResourceID string                 `json:"resourceId"`
	Access     *assets.ResourceAccess `json:"access,omitempty"`
	Error      *ResourceAccessFailure `json:"error,omitempty"`
}

func resolveResourceAccess(resource model.Resource, options assets.AccessOptions) (*assets.ResourceAccess, error) {
	storageSetting, err := currentPrivateStorageSetting()
	if err != nil {
		return nil, err
	}
	return resolveResourceAccessWithSetting(resource, options, storageSetting)
}

func resolveResourceAccessWithSetting(resource model.Resource, options assets.AccessOptions, storageSetting model.PrivateStorageSetting) (*assets.ResourceAccess, error) {
	allowPrivateProxy := allowPrivateProxyEnabled(storageSetting)
	var settings storage.Settings
	var err error
	if resourceStoredLocally(resource.Provider) {
		settings, err = storageSettingsForProvider(model.StorageProvider{Type: model.StorageProviderTypeLocal}, allowPrivateProxy)
		if err != nil {
			return nil, err
		}
	} else {
		provider, providerErr := storageProviderForResource(resource)
		if providerErr != nil {
			return nil, providerErr
		}
		settings, err = storageSettingsForProvider(provider, allowPrivateProxy)
		if err != nil {
			return nil, err
		}
	}
	absolute := options.Purpose == assets.PurposeProvider
	return assets.ResolveAccess(&resource, settings, options, time.Now().UTC(), func(variant assets.ResourceVariant, expires time.Time) (string, error) {
		return signedResourceAccessURL(&resource, variant, expires, absolute)
	})
}

// ResolveResourceFileAccess 为资源文件端点解析访问方式：download 走下载用途并带附件文件名，proxy 强制流式代理。
func ResolveResourceFileAccess(resource model.Resource, download bool, proxy bool, variant string) (*assets.ResourceAccess, error) {
	options := assets.AccessOptions{
		Variant:    assets.ResourceVariant(strings.TrimSpace(variant)),
		ForceProxy: proxy,
	}
	if download {
		options.Purpose = assets.PurposeDownload
		options.DownloadName = resourceDownloadName(resource)
	}
	return resolveResourceAccess(resource, options)
}

func ResourceDownloadName(resource model.Resource) string {
	return resourceDownloadName(resource)
}

func resourceDownloadName(resource model.Resource) string {
	name := path.Base(strings.TrimSpace(resource.ObjectKey))
	if name == "" || name == "." || name == "/" {
		name = resource.ID
	}
	return name
}

func providerResourceURL(resource model.Resource, expiresAt time.Time) (string, error) {
	access, err := resolveResourceAccess(resource, assets.AccessOptions{Purpose: assets.PurposeProvider, ExpiresAt: expiresAt, AllowProvider: true})
	if err != nil {
		return "", err
	}
	return access.URL, nil
}

func signedResourceAccessURL(resource *model.Resource, variant assets.ResourceVariant, expires time.Time, absolute bool) (string, error) {
	expiry := strconv.FormatInt(expires.Unix(), 10)
	signature := signPublicResource(resource.ID, string(variant), expiry)
	u := &url.URL{Path: "/api/public/resources/" + resource.ID + "/file"}
	q := u.Query()
	q.Set("expires", expiry)
	q.Set("signature", signature)
	q.Set("variant", string(variant))
	u.RawQuery = q.Encode()
	if !absolute {
		return u.String(), nil
	}
	base, err := publicResourceBaseURL()
	if err != nil {
		return "", err
	}
	relative := u.String()
	if base.Path == "" || base.Path == "/" {
		return base.ResolveReference(u).String(), nil
	}
	return strings.TrimRight(base.String(), "/") + relative, nil
}

// ResourceAccessBatch 批量解析当前用户资源的访问地址；单项失败不影响其他项。
func ResourceAccessBatch(ctx context.Context, requests []ResourceAccessRequest) ([]ResourceAccessResult, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	if len(requests) == 0 || len(requests) > 100 {
		return nil, kernel.BadAuthRequest("每批资源访问请求须为 1–100 项")
	}
	storageSetting, err := currentPrivateStorageSetting()
	if err != nil {
		return nil, err
	}
	results := make([]ResourceAccessResult, len(requests))
	for index, request := range requests {
		results[index].ResourceID = request.ResourceID
		options, err := assets.NormalizeAccessOptions(request.AccessOptions, false)
		if err != nil {
			results[index].Error = resourceAccessFailure(err)
			continue
		}
		resource, err := GetReadyResource(user.ID, request.ResourceID)
		if err != nil {
			results[index].Error = resourceAccessFailure(err)
			continue
		}
		access, err := resolveResourceAccessWithSetting(resource, options, storageSetting)
		if err != nil {
			results[index].Error = resourceAccessFailure(err)
			continue
		}
		results[index].Access = access
	}
	return results, nil
}

func resourceAccessFailure(err error) *ResourceAccessFailure {
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		return &ResourceAccessFailure{Code: appErr.Code, Reason: string(appErr.Reason), Message: appErr.Message}
	}
	return &ResourceAccessFailure{Code: 500, Reason: "resource_access_failed", Message: "资源访问失败"}
}
