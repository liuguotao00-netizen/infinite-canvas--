package service

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
	"mfncanvas/internal/shared/assets"
)

func (svc Service) resolveResourceAccess(resource storagedto.Resource, options assets.AccessOptions) (*assets.ResourceAccess, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return nil, err
	}
	return svc.resolveResourceAccessWithSetting(resource, options, NormalizePrivateStorageSetting(storageSetting))
}

func (svc Service) resolveResourceAccessWithSetting(resource storagedto.Resource, options assets.AccessOptions, storageSetting storagedto.PrivateStorageSetting) (*assets.ResourceAccess, error) {
	allowPrivateProxy := allowPrivateProxyEnabled(storageSetting)
	var settings storage.Settings
	var err error
	if ResourceStoredLocally(resource.Provider) {
		settings, err = svc.settingsForProvider(localDiskProvider(), allowPrivateProxy)
		if err != nil {
			return nil, err
		}
	} else {
		provider, providerErr := svc.providerForResource(resource)
		if providerErr != nil {
			return nil, providerErr
		}
		settings, err = svc.settingsForProvider(provider, allowPrivateProxy)
		if err != nil {
			return nil, err
		}
	}
	absolute := options.Purpose == assets.PurposeProvider
	return assets.ResolveAccess(ResourceAccessProjection(resource), settings, options, time.Now().UTC(), func(variant assets.ResourceVariant, expires time.Time) (string, error) {
		return svc.signedResourceAccessURL(&resource, variant, expires, absolute)
	})
}

func (svc Service) ResolveResourceFileAccess(resource storagedto.Resource, download bool, proxy bool, variant string) (*assets.ResourceAccess, error) {
	return svc.ResolveResourceFileAccessWithName(resource, download, proxy, variant, "")
}

// ResolveResourceFileAccessWithName 下载用途优先使用调用方规范化后的附件名，否则回退资源默认下载名。
func (svc Service) ResolveResourceFileAccessWithName(resource storagedto.Resource, download bool, proxy bool, variant string, downloadName string) (*assets.ResourceAccess, error) {
	options := assets.AccessOptions{
		Variant:    assets.ResourceVariant(strings.TrimSpace(variant)),
		ForceProxy: proxy,
	}
	if download {
		options.Purpose = assets.PurposeDownload
		options.DownloadName = NormalizedDownloadName(downloadName, BuildResourceDownloadName(resource))
	}
	return svc.resolveResourceAccess(resource, options)
}

func (svc Service) signedResourceAccessURL(resource *storagedto.Resource, variant assets.ResourceVariant, expires time.Time, absolute bool) (string, error) {
	expiry := strconv.FormatInt(expires.Unix(), 10)
	signature := SignPublicResource(resource.ID, string(variant), expiry)
	if signature == "" {
		return "", kernel.NewAppError(503, "资源访问地址签发失败")
	}
	u := &url.URL{Path: "/api/public/resources/" + resource.ID + "/file"}
	q := u.Query()
	q.Set("expires", expiry)
	q.Set("signature", signature)
	q.Set("variant", string(variant))
	u.RawQuery = q.Encode()
	if !absolute {
		return u.String(), nil
	}
	base, err := svc.publicResourceBaseURL()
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
func (svc Service) ResourceAccessBatch(ctx context.Context, requests []ResourceAccessRequest) ([]ResourceAccessResult, error) {
	if svc.deps.Users == nil {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	actor, ok := svc.deps.Users.UserFromContext(ctx)
	if !ok || actor.ID == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	if len(requests) == 0 || len(requests) > 100 {
		return nil, kernel.BadRequest("每批资源访问请求须为 1–100 项")
	}
	svc = svc.WithContext(ctx)
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return nil, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	results := make([]ResourceAccessResult, len(requests))
	for index, request := range requests {
		results[index].ResourceID = request.ResourceID
		options, err := assets.NormalizeAccessOptions(request.AccessOptions, false)
		if err != nil {
			results[index].Error = BuildResourceAccessFailure(err)
			continue
		}
		resource, err := svc.GetReadyResource(actor.ID, request.ResourceID)
		if err != nil {
			results[index].Error = BuildResourceAccessFailure(err)
			continue
		}
		access, err := svc.resolveResourceAccessWithSetting(resource, options, storageSetting)
		if err != nil {
			results[index].Error = BuildResourceAccessFailure(err)
			continue
		}
		results[index].Access = access
	}
	return results, nil
}
