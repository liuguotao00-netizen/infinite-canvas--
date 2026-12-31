package application

import (
	"context"
	"strings"

	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// ListUserVoices 返回当前用户的个人音色库列表。
func (svc Service) ListUserVoices(ctx context.Context, actor userprincipal.AuthUser) ([]usersdto.UserVoice, error) {
	return userssvc.ListCurrentUserVoices(ctx, svc.store, actor)
}

// CreateUserVoice 校验存储可写后创建当前用户的个人音色并同事务维护 resource_references。
func (svc Service) CreateUserVoice(ctx context.Context, actor userprincipal.AuthUser, req usersdto.CreateUserVoiceRequest) (usersdto.UserVoice, error) {
	if err := svc.requireStorageWritableForAnchor(actor.ID); err != nil {
		return usersdto.UserVoice{}, err
	}
	return userssvc.CreateCurrentUserVoice(ctx, svc.store, actor, req)
}

// UpdateUserVoice 校验存储可写后更新当前用户的个人音色并同事务维护 resource_references，提交后释放脱引资源。
func (svc Service) UpdateUserVoice(ctx context.Context, actor userprincipal.AuthUser, id string, req usersdto.UpdateUserVoiceRequest) (usersdto.UserVoice, error) {
	if err := svc.requireStorageWritableForAnchor(actor.ID); err != nil {
		return usersdto.UserVoice{}, err
	}
	updated, detachedIDs, err := userssvc.UpdateCurrentUserVoice(ctx, svc.store, actor, id, req)
	if err != nil {
		return usersdto.UserVoice{}, err
	}
	svc.releaseDetachedResourcesAfterCommit(ctx, actor.ID, detachedIDs)
	return updated, nil
}

// DeleteUserVoice 删除当前用户的个人音色、同事务解绑关联角色卡并清空 resource_references，提交后释放脱引资源。
func (svc Service) DeleteUserVoice(ctx context.Context, actor userprincipal.AuthUser, id string) error {
	detachedIDs, err := userssvc.DeleteCurrentUserVoice(ctx, svc.store, actor, id)
	if err != nil {
		return err
	}
	svc.releaseDetachedResourcesAfterCommit(ctx, actor.ID, detachedIDs)
	return nil
}

// ResolveCurrentUserVoice 按记录 ID 或 provider voiceId 单 SQL 精确查询指定用户的个人音色，供跨模块适配器调用。
func (svc Service) ResolveCurrentUserVoice(ctx context.Context, userID, voiceID string) (usersdto.UserVoice, error) {
	return userssvc.ResolveCurrentUserVoice(ctx, svc.store, userID, voiceID)
}

// ResolveAuthUser 按用户 ID 读取包含真实 Role 的 AuthUser 投影，供 Agent 等跨模块适配器保留管理员豁免等权限判定。
func (svc Service) ResolveAuthUser(ctx context.Context, userID string) (userprincipal.AuthUser, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return userprincipal.AuthUser{}, kernel.Unauthorized("未登录")
	}
	scoped := svc.store
	if ctx != nil {
		scoped = svc.store.WithContext(ctx)
	}
	user, found, err := userssvc.GetUserByID(scoped, uid)
	if err != nil {
		return userprincipal.AuthUser{}, err
	}
	if !found {
		return userprincipal.AuthUser{}, kernel.NotFound("用户不存在")
	}
	return userprincipal.AuthUser{
		ID:       user.ID,
		Username: user.Username,
		Role:     user.Role,
	}, nil
}
