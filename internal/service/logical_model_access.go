package service

import (
	"encoding/json"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// logicalGroupAccess 是逻辑模型路由/目录使用的用户分组上下文。
type logicalGroupAccess struct {
	userID           string
	isAdmin          bool
	allChannels      bool
	allowedChannels  map[string]bool
	groupCode        string
	groupMultiplier  int64
	overrideByKey    map[string]model.UserGroupModelOverride
}

func logicalGroupAccessForUser(user model.User) (*logicalGroupAccess, error) {
	code, _ := EffectiveUserGroupCode(user, time.Now().UTC())
	group, err := repository.GetUserGroupByCode(code)
	if err != nil || group == nil {
		group = &model.UserGroup{Code: model.DefaultUserGroupCode, RatioBasisPoints: 10000, AllChannels: true}
	}
	access := &logicalGroupAccess{
		userID: user.ID, isAdmin: user.Role == model.UserRoleAdmin,
		allChannels: group.AllChannels, groupCode: group.Code,
		groupMultiplier: group.RatioBasisPoints, allowedChannels: map[string]bool{},
		overrideByKey: map[string]model.UserGroupModelOverride{},
	}
	if access.groupMultiplier <= 0 {
		access.groupMultiplier = 10000
	}
	if !access.allChannels {
		ids, err := repository.ListUserGroupChannelIDs(group.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			access.allowedChannels[id] = true
		}
	}
	if strings.TrimSpace(group.ModelOverridesJSON) != "" {
		var overrides []model.UserGroupModelOverride
		if json.Unmarshal([]byte(group.ModelOverridesJSON), &overrides) == nil {
			for _, item := range overrides {
				key := strings.TrimSpace(item.ModelKey)
				if key != "" {
					access.overrideByKey[key] = item
				}
			}
		}
	}
	return access, nil
}

func logicalGroupAccessByID(userID string) (*logicalGroupAccess, error) {
	user, ok, err := repository.GetUserByID(userID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, BadAuthRequest("用户不存在")
	}
	return logicalGroupAccessForUser(user)
}

func (a *logicalGroupAccess) allowsChannel(channelID string) bool {
	if a == nil {
		return false
	}
	if a.isAdmin || a.allChannels {
		return true
	}
	return a.allowedChannels[strings.TrimSpace(channelID)]
}

func (a *logicalGroupAccess) pricing(currency string, modelKeys ...string) (groupPricing, error) {
	if a == nil {
		return groupPricing{}, BadAuthRequest("缺少用户分组上下文")
	}
	key := ""
	if len(modelKeys) > 0 {
		key = strings.TrimSpace(modelKeys[0])
	}
	if a.userID != "" {
		return loadGroupPricing(a.userID, currency, key)
	}
	return loadGroupPricing("", currency, key)
}