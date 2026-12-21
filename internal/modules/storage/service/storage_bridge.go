package service

import (
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/shared/assets"
)

// ProviderResourceURL 签发模型供应商专用的资源访问地址（允许 provider 用途）。
func (svc Service) ProviderResourceURL(resource storagedto.Resource, expiresAt time.Time) (string, error) {
	access, err := svc.resolveResourceAccess(resource, assets.AccessOptions{
		Purpose: assets.PurposeProvider, ExpiresAt: expiresAt, AllowProvider: true,
	})
	if err != nil {
		return "", err
	}
	return access.URL, nil
}
