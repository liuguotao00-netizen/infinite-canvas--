package service

import (
	gorm "gorm.io/gorm"

	"encoding/json"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	kernel "mfncanvas/internal/platform/kernel"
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
	MaxCharacterCards        int                               `json:"maxCharacterCards"`
	MaxProductCards          int                               `json:"maxProductCards"`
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
			return kernel.BadRequest("用户组 code 格式无效")
		}
	}
	if strings.TrimSpace(req.Name) == "" {
		return kernel.BadRequest("请填写用户组名称")
	}
	if req.RatioBasisPoints <= 0 || req.RatioBasisPoints > 1_000_000 {
		return kernel.BadRequest("倍率 basis points 无效")
	}
	if req.PointsPerUSDMicrocredits < 0 || req.PointsPerCNYMicrocredits < 0 {
		return kernel.BadRequest("汇率配置不能为负数")
	}
	if req.MaxCharacterCards < 0 || req.MaxCharacterCards > 1_000_000 {
		return kernel.BadRequest("角色卡上限需在 0 至 1000000 之间（0 表示不限）")
	}
	if req.MaxProductCards < 0 || req.MaxProductCards > 1_000_000 {
		return kernel.BadRequest("商品卡上限需在 0 至 1000000 之间（0 表示不限）")
	}
	if len(req.ModelOverrides) > 500 {
		return kernel.BadRequest("模型覆盖最多 500 条")
	}
	seenModels := make(map[string]struct{}, len(req.ModelOverrides))
	for _, ov := range req.ModelOverrides {
		modelKey := strings.TrimSpace(ov.ModelKey)
		if modelKey == "" {
			return kernel.BadRequest("模型覆盖的 modelKey 不能为空")
		}
		if _, dup := seenModels[modelKey]; dup {
			return kernel.BadRequest("模型覆盖存在重复的 modelKey: " + modelKey)
		}
		seenModels[modelKey] = struct{}{}
		if ov.RatioBasisPoints < 0 || ov.RatioBasisPoints > 1_000_000 {
			return kernel.BadRequest("模型覆盖倍率 basis points 无效")
		}
		if ov.PointsPerUSDMicrocredits < 0 || ov.PointsPerCNYMicrocredits < 0 {
			return kernel.BadRequest("模型覆盖汇率配置不能为负数")
		}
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

// ListUserGroups 查询全部用户组。
func ListUserGroups(store *gorm.DB) ([]usersdto.UserGroup, error) {
	return usersrepository.NewStore(store).ListUserGroups()
}

// GetUserGroupByID 按主键读取用户组。
func GetUserGroupByID(store *gorm.DB, id string) (*usersdto.UserGroup, error) {
	return usersrepository.NewStore(store).GetUserGroupByID(id)
}

// CreateUserGroupTx 在事务内创建用户组及渠道绑定。
func CreateUserGroupTx(tx *gorm.DB, group *usersdto.UserGroup, channelIDs []string) error {
	return usersrepository.NewStore(tx).CreateUserGroup(group, channelIDs)
}

// UpdateUserGroupTx 在事务内更新用户组及渠道绑定。
func UpdateUserGroupTx(tx *gorm.DB, group *usersdto.UserGroup, channelIDs []string) error {
	return usersrepository.NewStore(tx).UpdateUserGroup(group, channelIDs)
}

// LockUserGroupByIDTx 在事务内以 FOR UPDATE 锁定用户组行。
func LockUserGroupByIDTx(tx *gorm.DB, id string) (*usersdto.UserGroup, error) {
	return usersrepository.NewStore(tx).LockUserGroupByIDTx(id)
}

// CountUsersInGroupTx 统计分组下关联用户数。
func CountUsersInGroupTx(tx *gorm.DB, groupCode string) (int64, error) {
	return usersrepository.NewStore(tx).CountUsersInGroup(groupCode)
}

// DeleteUserGroupTx 在事务内删除用户组。
func DeleteUserGroupTx(tx *gorm.DB, id string) error {
	return usersrepository.NewStore(tx).DeleteUserGroup(id)
}

// UpdateUserGroupCodeTx 在事务内更新指定用户的用户组代码。
func UpdateUserGroupCodeTx(tx *gorm.DB, userID, groupCode string) error {
	return usersrepository.NewStore(tx).UpdateUserGroupCode(userID, groupCode)
}
