package application

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

func (svc Service) requireStorageWritableForAnchor(userID string) error {
	if svc.deps.RequireStorageWritable == nil {
		return nil
	}
	return svc.deps.RequireStorageWritable(userID)
}

func (svc Service) releaseDetachedResourcesAfterCommit(ctx context.Context, userID string, detachedIDs []string) {
	if len(detachedIDs) == 0 || svc.deps.ReleaseUnreferencedResources == nil {
		return
	}
	svc.deps.ReleaseUnreferencedResources(ctx, userID, detachedIDs)
}

// resolveAnchorCardQuotaTx 在已持有 users FOR UPDATE 行锁的事务 tx 内按当前用户生效用户组
// 解析角色卡/商品卡上限（0 表示不限；管理员不限）。
// 若生效用户组记录缺失，回退查询默认用户组配额，不再静默回退为 0=不限。
func (svc Service) resolveAnchorCardQuotaTx(tx *gorm.DB, actor userprincipal.AuthUser, isProduct bool) (int, error) {
	if actor.Role == usersdto.UserRoleAdmin {
		return 0, nil
	}
	code, _, err := svc.EffectiveGroupCodeForUserID(tx, actor.ID, time.Now().UTC())
	if err != nil {
		return 0, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		code = usersdto.DefaultUserGroupCode
	}
	group, err := userssvc.GetUserGroupByCode(tx, code)
	if err != nil {
		return 0, err
	}
	if group == nil && code != usersdto.DefaultUserGroupCode {
		group, err = userssvc.GetUserGroupByCode(tx, usersdto.DefaultUserGroupCode)
		if err != nil {
			return 0, err
		}
	}
	if group == nil {
		return 0, kernel.NewAppError(500, "默认用户组配置缺失，无法校验卡片配额")
	}
	if isProduct {
		return group.MaxProductCards, nil
	}
	return group.MaxCharacterCards, nil
}

// ListCharacterCards 分页查询当前用户的独立角色卡库。
func (svc Service) ListCharacterCards(ctx context.Context, actor userprincipal.AuthUser, filter usersdto.CharacterCardListFilter) (usersdto.CharacterCardListResponse, error) {
	return userssvc.ListCurrentUserCharacterCards(ctx, svc.store, actor, filter)
}

// GetCharacterCard 查询当前用户的单条独立角色卡详情。
func (svc Service) GetCharacterCard(ctx context.Context, actor userprincipal.AuthUser, id string) (usersdto.CharacterCardDTO, error) {
	return userssvc.GetCurrentUserCharacterCard(ctx, svc.store, actor, id)
}

// CreateCharacterCard 校验存储可写后创建当前用户的独立角色卡，在 users 行锁内校验生效用户组配额并同步 resource_references。
func (svc Service) CreateCharacterCard(ctx context.Context, actor userprincipal.AuthUser, req usersdto.SaveCharacterCardRequest) (usersdto.CharacterCardDTO, error) {
	if err := svc.requireStorageWritableForAnchor(actor.ID); err != nil {
		return usersdto.CharacterCardDTO{}, err
	}
	return userssvc.CreateCurrentUserCharacterCard(ctx, svc.store, actor, req, func(tx *gorm.DB) (int, error) {
		return svc.resolveAnchorCardQuotaTx(tx, actor, false)
	})
}

// UpdateCharacterCard 校验存储可写后以强乐观锁更新当前用户的独立角色卡，提交后释放脱引资源。
func (svc Service) UpdateCharacterCard(ctx context.Context, actor userprincipal.AuthUser, id string, req usersdto.SaveCharacterCardRequest) (usersdto.CharacterCardDTO, error) {
	if err := svc.requireStorageWritableForAnchor(actor.ID); err != nil {
		return usersdto.CharacterCardDTO{}, err
	}
	updated, detachedIDs, err := userssvc.UpdateCurrentUserCharacterCard(ctx, svc.store, actor, id, req)
	if err != nil {
		return usersdto.CharacterCardDTO{}, err
	}
	svc.releaseDetachedResourcesAfterCommit(ctx, actor.ID, detachedIDs)
	return updated, nil
}

// DeleteCharacterCard 删除当前用户的独立角色卡并清空其全部 resource_references，提交后释放脱引资源。
func (svc Service) DeleteCharacterCard(ctx context.Context, actor userprincipal.AuthUser, id string) error {
	detachedIDs, err := userssvc.DeleteCurrentUserCharacterCard(ctx, svc.store, actor, id)
	if err != nil {
		return err
	}
	svc.releaseDetachedResourcesAfterCommit(ctx, actor.ID, detachedIDs)
	return nil
}

// ListProductCards 分页查询当前用户的独立商品卡库。
func (svc Service) ListProductCards(ctx context.Context, actor userprincipal.AuthUser, filter usersdto.ProductCardListFilter) (usersdto.ProductCardListResponse, error) {
	return userssvc.ListCurrentUserProductCards(ctx, svc.store, actor, filter)
}

// GetProductCard 查询当前用户的单条独立商品卡详情。
func (svc Service) GetProductCard(ctx context.Context, actor userprincipal.AuthUser, id string) (usersdto.ProductCardDTO, error) {
	return userssvc.GetCurrentUserProductCard(ctx, svc.store, actor, id)
}

// CreateProductCard 校验存储可写后创建当前用户的独立商品卡，在 users 行锁内校验生效用户组配额并同步 resource_references。
func (svc Service) CreateProductCard(ctx context.Context, actor userprincipal.AuthUser, req usersdto.SaveProductCardRequest) (usersdto.ProductCardDTO, error) {
	if err := svc.requireStorageWritableForAnchor(actor.ID); err != nil {
		return usersdto.ProductCardDTO{}, err
	}
	return userssvc.CreateCurrentUserProductCard(ctx, svc.store, actor, req, func(tx *gorm.DB) (int, error) {
		return svc.resolveAnchorCardQuotaTx(tx, actor, true)
	})
}

// UpdateProductCard 校验存储可写后以强乐观锁更新当前用户的独立商品卡，提交后释放脱引资源。
func (svc Service) UpdateProductCard(ctx context.Context, actor userprincipal.AuthUser, id string, req usersdto.SaveProductCardRequest) (usersdto.ProductCardDTO, error) {
	if err := svc.requireStorageWritableForAnchor(actor.ID); err != nil {
		return usersdto.ProductCardDTO{}, err
	}
	updated, detachedIDs, err := userssvc.UpdateCurrentUserProductCard(ctx, svc.store, actor, id, req)
	if err != nil {
		return usersdto.ProductCardDTO{}, err
	}
	svc.releaseDetachedResourcesAfterCommit(ctx, actor.ID, detachedIDs)
	return updated, nil
}

// DeleteProductCard 删除当前用户的独立商品卡并清空其全部 resource_references，提交后释放脱引资源。
func (svc Service) DeleteProductCard(ctx context.Context, actor userprincipal.AuthUser, id string) error {
	detachedIDs, err := userssvc.DeleteCurrentUserProductCard(ctx, svc.store, actor, id)
	if err != nil {
		return err
	}
	svc.releaseDetachedResourcesAfterCommit(ctx, actor.ID, detachedIDs)
	return nil
}
