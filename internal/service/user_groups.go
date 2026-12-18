package service

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/service/audit"
	"regexp"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

var userGroupCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

type UserGroupRequest struct {
	Code                     string                         `json:"code"`
	Name                     string                         `json:"name"`
	Description              string                         `json:"description"`
	BadgeLabel               string                         `json:"badgeLabel"`
	BadgeStyle               string                         `json:"badgeStyle"`
	SortOrder                int                            `json:"sortOrder"`
	RatioBasisPoints         int64                          `json:"ratioBasisPoints"`
	PointsPerUSDMicrocredits int64                          `json:"pointsPerUsdMicrocredits"`
	PointsPerCNYMicrocredits int64                          `json:"pointsPerCnyMicrocredits"`
	AllChannels              bool                           `json:"allChannels"`
	ChannelIDs               []string                       `json:"channelIds"`
	ModelOverrides           []model.UserGroupModelOverride `json:"modelOverrides"`
}

type UserGroupView struct {
	model.UserGroup
	IsDefault      bool                           `json:"isDefault"`
	ChannelIDs     []string                       `json:"channelIds"`
	ModelOverrides []model.UserGroupModelOverride `json:"modelOverrides"`
	UserCount      int64                          `json:"userCount"`
}

// UserGroupListView 管理端用户组列表。
type UserGroupListView struct {
	Groups []UserGroupView `json:"groups"`
}

func ListUserGroups(actor model.AuthUser) (UserGroupListView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return UserGroupListView{}, err
	}
	groups, err := repository.ListUserGroups()
	if err != nil {
		return UserGroupListView{}, err
	}
	views := make([]UserGroupView, 0, len(groups))
	for _, g := range groups {
		view, err := toUserGroupView(g)
		if err != nil {
			return UserGroupListView{}, err
		}
		views = append(views, view)
	}
	return UserGroupListView{Groups: views}, nil
}

func CreateUserGroup(actor model.AuthUser, req UserGroupRequest) (*UserGroupView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	if err := validateUserGroupRequest(req, true); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	overrides, _ := json.Marshal(req.ModelOverrides)
	group := model.UserGroup{
		ID: newID("ug"), Code: strings.TrimSpace(req.Code), Name: strings.TrimSpace(req.Name),
		Description: truncateRunes(strings.TrimSpace(req.Description), 500),
		BadgeLabel:  truncateRunes(strings.TrimSpace(req.BadgeLabel), 16),
		BadgeStyle:  normalizeBadgeStyle(req.BadgeStyle), SortOrder: req.SortOrder,
		RatioBasisPoints: req.RatioBasisPoints, PointsPerUSDMicrocredits: req.PointsPerUSDMicrocredits,
		PointsPerCNYMicrocredits: req.PointsPerCNYMicrocredits, AllChannels: req.AllChannels,
		ModelOverridesJSON: string(overrides), CreatedAt: now, UpdatedAt: now,
	}
	if err := repository.CreateUserGroup(&group, req.ChannelIDs); err != nil {
		return nil, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "user_group.create", "user_group", group.ID, "创建用户组", map[string]any{"code": group.Code})
	view, err := toUserGroupView(group)
	return &view, err
}

func UpdateUserGroup(actor model.AuthUser, id string, req UserGroupRequest) (*UserGroupView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	req.Code = "" // immutable
	if err := validateUserGroupRequest(req, false); err != nil {
		return nil, err
	}
	group, err := repository.GetUserGroupByID(id)
	if err != nil {
		return nil, err
	}
	overrides, _ := json.Marshal(req.ModelOverrides)
	group.Name = strings.TrimSpace(req.Name)
	group.Description = truncateRunes(strings.TrimSpace(req.Description), 500)
	group.BadgeLabel = truncateRunes(strings.TrimSpace(req.BadgeLabel), 16)
	group.BadgeStyle = normalizeBadgeStyle(req.BadgeStyle)
	group.SortOrder = req.SortOrder
	group.RatioBasisPoints = req.RatioBasisPoints
	group.PointsPerUSDMicrocredits = req.PointsPerUSDMicrocredits
	group.PointsPerCNYMicrocredits = req.PointsPerCNYMicrocredits
	group.AllChannels = req.AllChannels
	group.ModelOverridesJSON = string(overrides)
	group.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := repository.UpdateUserGroup(group, req.ChannelIDs); err != nil {
		return nil, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "user_group.update", "user_group", group.ID, "更新用户组", map[string]any{"code": group.Code})
	view, err := toUserGroupView(*group)
	return &view, err
}

func DeleteUserGroup(actor model.AuthUser, id string) error {
	if err := requireAdminAuth(actor); err != nil {
		return err
	}
	group, err := repository.GetUserGroupByID(id)
	if err != nil {
		return err
	}
	if group.Code == model.DefaultUserGroupCode {
		return errors.New("不能删除默认用户组")
	}
	count, err := repository.CountUsersInGroup(group.Code)
	if err != nil {
		return err
	}
	if count > 0 {
		return storageCapacityError{message: "用户组仍有用户，无法删除", code: "user_group_in_use"}
	}
	if cards, err := repository.CountMembershipProductsByGroup(group.Code); err != nil {
		return err
	} else if cards > 0 {
		return errors.New("仍有启用的会员卡引用该用户组")
	}
	if activeOrders, err := repository.CountActiveMembershipPaymentOrdersByGroup(group.Code, time.Now().UTC()); err != nil {
		return err
	} else if activeOrders > 0 {
		return errors.New("仍有未过期会员支付订单引用该用户组")
	}
	if err := repository.DeleteUserGroup(id); err != nil {
		return err
	}
	_ = audit.AppendAdminAudit(actor.ID, "user_group.delete", "user_group", id, "删除用户组", map[string]any{"code": group.Code})
	return nil
}

func EffectiveUserGroupCode(user model.User, now time.Time) (string, string) {
	code := strings.TrimSpace(user.UserGroup)
	if code == "" {
		code = model.DefaultUserGroupCode
	}
	endsAt := ""
	if groupCode, groupEnd, ok := repository.ActiveMembershipFromPaymentOrders(user.ID, now); ok {
		code = groupCode
		endsAt = groupEnd
		return code, endsAt
	}
	if user.MembershipUntil != "" {
		if until, err := time.Parse(time.RFC3339, user.MembershipUntil); err == nil && now.Before(until) && code != model.DefaultUserGroupCode {
			endsAt = user.MembershipUntil
		}
	}
	return code, endsAt
}

// AdminSetUserGroupResult 设置用户组结果。
type AdminSetUserGroupResult struct {
	UserID    string `json:"userId"`
	GroupCode string `json:"groupCode"`
}

func AdminSetUserGroup(actor model.AuthUser, userID, groupCode string) (AdminSetUserGroupResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminSetUserGroupResult{}, err
	}
	code := strings.TrimSpace(groupCode)
	if code == "" {
		code = model.DefaultUserGroupCode
	}
	group, err := repository.GetUserGroupByCode(code)
	if err != nil {
		return AdminSetUserGroupResult{}, err
	}
	if group == nil {
		return AdminSetUserGroupResult{}, errors.New("用户组不存在")
	}
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return AdminSetUserGroupResult{}, err
	}
	if !ok {
		return AdminSetUserGroupResult{}, errors.New("用户不存在")
	}
	if err := repository.UpdateUserGroupCode(user.ID, group.Code); err != nil {
		return AdminSetUserGroupResult{}, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "user.set_group", "user", user.ID, "设置用户组", map[string]any{"groupCode": group.Code})
	return AdminSetUserGroupResult{UserID: user.ID, GroupCode: group.Code}, nil
}

func PublicUserGroupFor(user model.User) model.PublicUserGroup {
	code, endsAt := EffectiveUserGroupCode(user, time.Now().UTC())
	group, err := repository.GetUserGroupByCode(code)
	if err != nil || group == nil {
		return model.PublicUserGroup{Code: model.DefaultUserGroupCode, Name: "默认组", BadgeStyle: "none", RatioBasisPoints: 10000, MembershipEndsAt: endsAt}
	}
	return model.PublicUserGroup{
		Code: group.Code, Name: group.Name, BadgeLabel: group.BadgeLabel, BadgeStyle: group.BadgeStyle,
		RatioBasisPoints: group.RatioBasisPoints, MembershipEndsAt: endsAt,
	}
}

func validateUserGroupRequest(req UserGroupRequest, creating bool) error {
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

func normalizeBadgeStyle(style string) string {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "vip", "svip":
		return strings.ToLower(style)
	default:
		return "none"
	}
}

func toUserGroupView(group model.UserGroup) (UserGroupView, error) {
	channels, err := repository.ListUserGroupChannelIDs(group.ID)
	if err != nil {
		return UserGroupView{}, err
	}
	var overrides []model.UserGroupModelOverride
	if strings.TrimSpace(group.ModelOverridesJSON) != "" {
		_ = json.Unmarshal([]byte(group.ModelOverridesJSON), &overrides)
	}
	count, err := repository.CountUsersInGroup(group.Code)
	if err != nil {
		return UserGroupView{}, err
	}
	return UserGroupView{
		UserGroup: group, IsDefault: group.Code == model.DefaultUserGroupCode,
		ChannelIDs: channels, ModelOverrides: overrides, UserCount: count,
	}, nil
}
