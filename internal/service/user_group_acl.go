package service

import (
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// RequireUserChannelAccess 按有效用户组渠道白名单校验；管理员可见性放行但仍应走组计价。
func RequireUserChannelAccess(user model.User, channelID string, isAdmin bool) error {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil
	}
	if isAdmin {
		return nil
	}
	code, _ := EffectiveUserGroupCode(user, time.Now().UTC())
	group, err := repository.GetUserGroupByCode(code)
	if err != nil {
		return err
	}
	if group == nil || group.AllChannels {
		return nil
	}
	ids, err := repository.ListUserGroupChannelIDs(group.ID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if id == channelID {
			return nil
		}
	}
	return storageCapacityError{message: "当前用户组不可使用该渠道", code: "channel_not_allowed"}
}

func RequireAuthUserChannelAccess(actor model.AuthUser, channelID string) error {
	user, ok, err := repository.GetUserByID(actor.ID)
	if err != nil {
		return err
	}
	if !ok {
		return storageCapacityError{message: "用户不存在", code: "channel_not_allowed"}
	}
	return RequireUserChannelAccess(user, channelID, actor.Role == model.UserRoleAdmin)
}
