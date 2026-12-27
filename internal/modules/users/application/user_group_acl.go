package application

import (
	"strings"
	"time"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// RequireUserChannelAccess 按有效用户组渠道白名单校验；管理员可见性放行但仍应走组计价。
func (svc Service) RequireUserChannelAccess(user usersdto.User, channelID string, isAdmin bool) error {
	return svc.requireUserChannelAccess(svc.store, user, channelID, isAdmin)
}

func (svc Service) requireUserChannelAccess(store *gorm.DB, user usersdto.User, channelID string, isAdmin bool) error {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil
	}
	if isAdmin {
		return nil
	}
	store = svc.storeWith(store)
	code, _, err := svc.EffectiveUserGroupCodeForUser(store, user, time.Now().UTC())
	if err != nil {
		return err
	}
	group, err := usersrepository.NewStore(store).GetUserGroupByCode(code)
	if err != nil {
		return err
	}
	if group == nil || group.AllChannels {
		return nil
	}
	ids, err := usersrepository.NewStore(store).ListUserGroupChannelIDs(group.ID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if id == channelID {
			return nil
		}
	}
	return kernel.NewBusinessError(kernel.ReasonChannelNotAllowed, "当前用户组不可使用该渠道")
}

// RequireAuthUserChannelAccess 按登录用户 ID 校验渠道访问权限。
func (svc Service) RequireAuthUserChannelAccess(actor usersdto.AuthUser, channelID string) error {
	store := svc.store
	user, ok, err := usersrepository.NewStore(store).GetUserByID(actor.ID)
	if err != nil {
		return err
	}
	if !ok {
		return kernel.NewBusinessError(kernel.ReasonChannelNotAllowed, "用户不存在")
	}
	return svc.requireUserChannelAccess(store, user, channelID, actor.Role == usersdto.UserRoleAdmin)
}
