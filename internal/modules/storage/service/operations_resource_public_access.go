package service

import (
	"errors"
	"strings"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// GetPublicReadyResource 校验签名后返回就绪资源。
func (svc Service) GetPublicReadyResource(id, expires, signature, variant string) (storagedto.Resource, error) {
	store := svc.store
	variant = strings.TrimSpace(variant)
	if variant == "" {
		variant = PublicResourceVariantOriginal
	}
	if err := VerifyPublicResourceSignature(id, variant, expires, signature); err != nil {
		return storagedto.Resource{}, err
	}
	resource, err := storagerepository.NewStore(store).GetResource(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return storagedto.Resource{}, kernel.NotFound("资源不存在")
		}
		return storagedto.Resource{}, err
	}
	if resource.Status != storagedto.ResourceStatusReady {
		return storagedto.Resource{}, kernel.Conflict("资源尚未就绪")
	}
	return resource, nil
}
