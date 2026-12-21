package service

import (
	gorm "gorm.io/gorm"

	"encoding/json"
	"errors"

	usersdto "mfncanvas/internal/modules/users/dto"

	usersrepository "mfncanvas/internal/modules/users/repository"
	"regexp"
	"strings"
)

var userGroupCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

type UserGroupRequest struct {
	Code                     string                            `json:"code"`
	Name                     string                            `json:"name"`
	Description              string                            `json:"description"`
	BadgeLabel               string                            `json:"badgeLabel"`
	BadgeStyle               string                            `json:"badgeStyle"`
	SortOrder                int                               `json:"sortOrder"`
	RatioBasisPoints         int64                             `json:"ratioBasisPoints"`
	PointsPerUSDMicrocredits int64                             `json:"pointsPerUsdMicrocredits"`
	PointsPerCNYMicrocredits int64                             `json:"pointsPerCnyMicrocredits"`
	AllChannels              bool                              `json:"allChannels"`
	ChannelIDs               []string                          `json:"channelIds"`
	ModelOverrides           []usersdto.UserGroupModelOverride `json:"modelOverrides"`
}

type UserGroupView struct {
	usersdto.UserGroup
	IsDefault      bool                              `json:"isDefault"`
	ChannelIDs     []string                          `json:"channelIds"`
	ModelOverrides []usersdto.UserGroupModelOverride `json:"modelOverrides"`
	UserCount      int64                             `json:"userCount"`
}

// UserGroupListView 管理端用户组列表。
type UserGroupListView struct {
	Groups []UserGroupView `json:"groups"`
}

// AdminSetUserGroupResult 设置用户组结果。
type AdminSetUserGroupResult struct {
	UserID    string `json:"userId"`
	GroupCode string `json:"groupCode"`
}

func ValidateUserGroupRequest(req UserGroupRequest, creating bool) error {
	if creating {
		code := strings.TrimSpace(req.Code)
		if !userGroupCodePattern.MatchString(code) {
			return errors.New("用户组 code 格式无效")
		}
	}
	if strings.TrimSpace(req.Name) == "" {
		return errors.New("请填写用户组名称")
	}
	if req.RatioBasisPoints <= 0 || req.RatioBasisPoints > 1_000_000 {
		return errors.New("倍率 basis points 无效")
	}
	if len(req.ModelOverrides) > 500 {
		return errors.New("模型覆盖最多 500 条")
	}
	return nil
}

func NormalizeBadgeStyle(style string) string {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "vip", "svip":
		return strings.ToLower(style)
	default:
		return "none"
	}
}

func ToUserGroupView(store *gorm.DB, group usersdto.UserGroup) (UserGroupView, error) {
	channels, err := usersrepository.NewStore(store).ListUserGroupChannelIDs(group.ID)
	if err != nil {
		return UserGroupView{}, err
	}
	var overrides []usersdto.UserGroupModelOverride
	if strings.TrimSpace(group.ModelOverridesJSON) != "" {
		_ = json.Unmarshal([]byte(group.ModelOverridesJSON), &overrides)
	}
	count, err := usersrepository.NewStore(store).CountUsersInGroup(group.Code)
	if err != nil {
		return UserGroupView{}, err
	}
	return UserGroupView{
		UserGroup: group, IsDefault: group.Code == usersdto.DefaultUserGroupCode,
		ChannelIDs: channels, ModelOverrides: overrides, UserCount: count,
	}, nil
}
