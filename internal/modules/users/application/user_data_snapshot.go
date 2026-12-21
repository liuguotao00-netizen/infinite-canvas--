package application

import (
	"context"
	"errors"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// CurrentUserDataSnapshot 返回账号工作区快照：画布全文 + 素材版本戳。
// 画布项目读取与 owner_key 解析由 bootstrap 注入的 canvas 模块公开函数完成。
func (svc Service) CurrentUserDataSnapshot(ctx context.Context) (userssvc.UserDataSnapshot, error) {
	store := svc.store
	user, ok := userssvc.UserFromContext(ctx)
	if !ok || user.ID == "" {
		return userssvc.UserDataSnapshot{}, errors.New(kernel.MsgLoginRequired)
	}
	if svc.deps.OwnerKey == nil || svc.deps.CanvasProjects == nil {
		return userssvc.UserDataSnapshot{}, errors.New("画布快照依赖尚未初始化")
	}
	ownerKey, err := svc.deps.OwnerKey(ctx)
	if err != nil {
		return userssvc.UserDataSnapshot{}, err
	}
	projects, err := svc.deps.CanvasProjects(store, ownerKey)
	if err != nil {
		return userssvc.UserDataSnapshot{}, err
	}
	revisions, err := usersrepository.NewStore(store).ListAssetRevisions(user.ID)
	if err != nil {
		return userssvc.UserDataSnapshot{}, err
	}
	if revisions == nil {
		revisions = []usersdto.AssetRevision{}
	}
	return userssvc.UserDataSnapshot{Projects: projects, AssetRevisions: revisions}, nil
}

var _ = gorm.ErrRecordNotFound
