package application

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// EffectiveGroupCodeForUserID 按用户 ID 解析当前生效用户组；用户不存在返回空而不报错，会员读取失败显式返回错误。
func (svc Service) EffectiveGroupCodeForUserID(store *gorm.DB, userID string, at time.Time) (string, string, error) {
	user, ok, err := usersrepository.NewStore(store).GetUserByID(strings.TrimSpace(userID))
	if err != nil || !ok {
		return "", "", err
	}
	code, endsAt, err := svc.EffectiveUserGroupCodeForUser(store, user, at)
	if err != nil {
		return "", "", err
	}
	return code, endsAt, nil
}

// UserGroupPricingByCode 返回指定用户组的计价参数投影。
func (svc Service) UserGroupPricingByCode(store *gorm.DB, code string) (*usersdto.UserGroupPricing, error) {
	group, err := usersrepository.NewStore(store).GetUserGroupByCode(strings.TrimSpace(code))
	if err != nil || group == nil {
		return nil, err
	}
	return &usersdto.UserGroupPricing{
		Code: group.Code, RatioBasisPoints: group.RatioBasisPoints,
		PointsPerUSDMicrocredits: group.PointsPerUSDMicrocredits,
		PointsPerCNYMicrocredits: group.PointsPerCNYMicrocredits,
		ModelOverridesJSON:       group.ModelOverridesJSON,
	}, nil
}

// GroupAccessForUser 解析用户当前生效分组的渠道权限与计价倍率。
func (svc Service) GroupAccessForUser(store *gorm.DB, userID string) (usersdto.GroupAccess, error) {
	store = svc.storeWith(store)
	user, ok, err := usersrepository.NewStore(store).GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return usersdto.GroupAccess{}, err
	}
	if !ok {
		return usersdto.GroupAccess{}, kernel.BadRequest("用户不存在")
	}
	code, _, err := svc.EffectiveUserGroupCodeForUser(store, user, time.Now().UTC())
	if err != nil {
		return usersdto.GroupAccess{}, err
	}
	group, err := usersrepository.NewStore(store).GetUserGroupByCode(code)
	if err != nil {
		return usersdto.GroupAccess{}, err
	}
	if group == nil {
		group = &usersdto.UserGroup{Code: usersdto.DefaultUserGroupCode, RatioBasisPoints: 10000, AllChannels: true}
	}
	access := usersdto.GroupAccess{
		UserID: user.ID, IsAdmin: user.Role == usersdto.UserRoleAdmin,
		GroupCode: group.Code, AllChannels: group.AllChannels,
		MultiplierBPS: group.RatioBasisPoints, AllowedChannels: map[string]bool{},
		ModelOverrides: map[string]usersdto.GroupModelOverride{},
	}
	if access.MultiplierBPS <= 0 {
		access.MultiplierBPS = 10000
	}
	if strings.TrimSpace(group.ModelOverridesJSON) != "" {
		_ = json.Unmarshal([]byte(group.ModelOverridesJSON), &access.ModelOverrides)
	}
	if !access.AllChannels {
		ids, err := usersrepository.NewStore(store).ListUserGroupChannelIDs(group.ID)
		if err != nil {
			return usersdto.GroupAccess{}, err
		}
		for _, id := range ids {
			access.AllowedChannels[id] = true
		}
	}
	return access, nil
}

// RequireChannelAccessByUserID 按用户当前生效用户组校验系统渠道访问权限。
func (svc Service) RequireChannelAccessByUserID(store *gorm.DB, userID, channelID string) error {
	store = svc.storeWith(store)
	user, ok, err := usersrepository.NewStore(store).GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return err
	}
	if !ok {
		return kernel.NewBusinessError(kernel.ReasonChannelNotAllowed, "用户不存在")
	}
	return svc.requireUserChannelAccess(store, user, channelID, user.Role == usersdto.UserRoleAdmin)
}

func (svc Service) storeWith(store *gorm.DB) *gorm.DB {
	if store != nil {
		return store
	}
	return svc.store
}
