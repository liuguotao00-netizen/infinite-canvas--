package service

import (
	"errors"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/assets"
	"path"
	"strings"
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

// resourceAccessProjection 把持久化资源映射为 shared/assets 的只读投影。
// shared 层只依赖该投影，不反向依赖 model；映射字段必须与数据库真相源保持一致。
func ResourceAccessProjection(resource storagedto.Resource) *assets.Resource {
	return &assets.Resource{
		ID:                resource.ID,
		Status:            string(resource.Status),
		Provider:          resource.Provider,
		ObjectKey:         resource.ObjectKey,
		MimeType:          resource.MimeType,
		ETag:              resource.ETag,
		PlaybackStatus:    resource.PlaybackStatus,
		PlaybackObjectKey: resource.PlaybackObjectKey,
	}
}

// normalizedDownloadName 把客户端声明的下载名收敛为单段文件名，避免路径或控制字符进入响应头。
func NormalizedDownloadName(name, fallback string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		return fallback
	}
	return name
}

func ResourceDownloadName(resource storagedto.Resource) string {
	return BuildResourceDownloadName(resource)
}

func BuildResourceDownloadName(resource storagedto.Resource) string {
	name := path.Base(strings.TrimSpace(resource.ObjectKey))
	if name == "" || name == "." || name == "/" {
		name = resource.ID
	}
	return name
}

func BuildResourceAccessFailure(err error) *ResourceAccessFailure {
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		status := appErr.Status
		if status < 400 || status > 599 {
			status = kernel.CodeInternal
		}
		reason := appErr.Reason
		if reason == "" {
			reason = kernel.ReasonForStatus(status)
		}
		return &ResourceAccessFailure{Code: status, Reason: string(reason), Message: appErr.Message}
	}
	return &ResourceAccessFailure{Code: kernel.CodeInternal, Reason: string(kernel.ReasonResourceAccessFailed), Message: "资源访问失败"}
}
