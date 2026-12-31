package application

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"

	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

func requireAdminActor(actor usersdto.Actor) error {
	if actor.Role != string(usersdto.UserRoleAdmin) {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

// ListUserGroups 管理端列出全部用户组及用户数。
func (svc Service) ListUserGroups(actor usersdto.Actor) (userssvc.UserGroupListView, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return userssvc.UserGroupListView{}, err
	}
	groups, err := userssvc.ListUserGroups(store)
	if err != nil {
		return userssvc.UserGroupListView{}, err
	}
	views := make([]userssvc.UserGroupView, 0, len(groups))
	for _, g := range groups {
		view, err := userssvc.ToUserGroupView(store, g)
		if err != nil {
			return userssvc.UserGroupListView{}, err
		}
		views = append(views, view)
	}
	return userssvc.UserGroupListView{Groups: views}, nil
}

// CreateUserGroup 创建用户组并记录管理员审计。
func (svc Service) CreateUserGroup(actor usersdto.Actor, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	if err := userssvc.ValidateUserGroupRequest(req, true); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	overrides, _ := json.Marshal(req.ModelOverrides)
	group := usersdto.UserGroup{
		ID: kernel.PrefixedID("ug"), Code: strings.TrimSpace(req.Code), Name: strings.TrimSpace(req.Name),
		Description: storagesvc.TruncateRunes(strings.TrimSpace(req.Description), 500),
		BadgeLabel:  storagesvc.TruncateRunes(strings.TrimSpace(req.BadgeLabel), 16),
		BadgeStyle:  userssvc.NormalizeBadgeStyle(req.BadgeStyle), SortOrder: req.SortOrder,
		RatioBasisPoints: req.RatioBasisPoints, PointsPerUSDMicrocredits: req.PointsPerUSDMicrocredits,
		PointsPerCNYMicrocredits: req.PointsPerCNYMicrocredits, AllChannels: req.AllChannels,
		MaxCharacterCards: req.MaxCharacterCards, MaxProductCards: req.MaxProductCards,
		ModelOverridesJSON: string(overrides), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.CreateUserGroupTx(tx, &group, req.ChannelIDs); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "user_group.create", string(audit.TargetTypeUserGroup), group.ID, "创建用户组", map[string]any{"code": group.Code})
	}); err != nil {
		return nil, err
	}
	view, err := userssvc.ToUserGroupView(store, group)
	return &view, err
}

// UpdateUserGroup 更新用户组；code 不可变。
func (svc Service) UpdateUserGroup(actor usersdto.Actor, id string, req userssvc.UserGroupRequest) (*userssvc.UserGroupView, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	req.Code = "" // immutable
	if err := userssvc.ValidateUserGroupRequest(req, false); err != nil {
		return nil, err
	}
	group, err := userssvc.GetUserGroupByID(store, id)
	if err != nil {
		return nil, err
	}
	overrides, _ := json.Marshal(req.ModelOverrides)
	group.Name = strings.TrimSpace(req.Name)
	group.Description = storagesvc.TruncateRunes(strings.TrimSpace(req.Description), 500)
	group.BadgeLabel = storagesvc.TruncateRunes(strings.TrimSpace(req.BadgeLabel), 16)
	group.BadgeStyle = userssvc.NormalizeBadgeStyle(req.BadgeStyle)
	group.SortOrder = req.SortOrder
	group.RatioBasisPoints = req.RatioBasisPoints
	group.PointsPerUSDMicrocredits = req.PointsPerUSDMicrocredits
	group.PointsPerCNYMicrocredits = req.PointsPerCNYMicrocredits
	group.AllChannels = req.AllChannels
	group.MaxCharacterCards = req.MaxCharacterCards
	group.MaxProductCards = req.MaxProductCards
	group.ModelOverridesJSON = string(overrides)
	group.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.UpdateUserGroupTx(tx, group, req.ChannelIDs); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "user_group.update", string(audit.TargetTypeUserGroup), group.ID, "更新用户组", map[string]any{"code": group.Code})
	}); err != nil {
		return nil, err
	}
	view, err := userssvc.ToUserGroupView(store, *group)
	return &view, err
}

// DeleteUserGroup 在单一事务内锁定用户组行（FOR UPDATE）后，依次校验关联用户、全部会员卡（不论启停）、
// 全部非已入账会员支付订单（含过期防迟到补单）及未到期生效会员期，均无引用时才允许删除。
func (svc Service) DeleteUserGroup(actor usersdto.Actor, id string) error {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return err
	}
	return store.Transaction(func(tx *gorm.DB) error {
		group, err := userssvc.LockUserGroupByIDTx(tx, id)
		if err != nil {
			return err
		}
		if group.Code == usersdto.DefaultUserGroupCode {
			return kernel.BadRequest("不能删除默认用户组")
		}
		count, err := userssvc.CountUsersInGroupTx(tx, group.Code)
		if err != nil {
			return err
		}
		if count > 0 {
			return kernel.NewBusinessError(kernel.ReasonUserGroupInUse, "用户组仍有用户，无法删除")
		}
		if svc.deps.CountMembershipProductsByGroup == nil {
			return kernel.InternalError("用户组会员商品引用检查依赖未初始化")
		}
		if cards, err := svc.deps.CountMembershipProductsByGroup(tx, group.Code); err != nil {
			return err
		} else if cards > 0 {
			return kernel.Conflict("仍有会员卡引用该用户组，无法删除")
		}
		if svc.deps.CountActiveMembershipPaymentOrdersByGroup == nil {
			return kernel.InternalError("用户组活跃会员订单引用检查依赖未初始化")
		}
		if activeOrders, err := svc.deps.CountActiveMembershipPaymentOrdersByGroup(tx, group.Code, time.Now().UTC()); err != nil {
			return err
		} else if activeOrders > 0 {
			return kernel.Conflict("仍有未完成或未到期的会员支付订单引用该用户组，无法删除")
		}
		if err := userssvc.DeleteUserGroupTx(tx, id); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "user_group.delete", string(audit.TargetTypeUserGroup), id, "删除用户组", map[string]any{"code": group.Code})
	})
}

// EffectiveUserGroupCodeForUser 计算当前生效用户组与会员到期时间。
// 活跃会员组来自支付订单，由 bootstrap 注入的 payment 模块函数提供；读取失败向上返回错误，禁止回落基础组。
func (svc Service) EffectiveUserGroupCodeForUser(store *gorm.DB, user usersdto.User, now time.Time) (string, string, error) {
	return EffectiveUserGroupCodeWith(store, user, now, svc.deps.ActiveMembership)
}

// EffectiveUserGroupCodeWith 允许只持有会员解析函数的调用方复用同一生效用户组规则。
// 会员解析依赖缺失或读取失败必须显式向上返回错误（fail-closed），避免报价/权限/权益降级到基础组。
func EffectiveUserGroupCodeWith(store *gorm.DB, user usersdto.User, now time.Time, activeMembership func(*gorm.DB, string, time.Time) (string, string, bool, error)) (string, string, error) {
	if activeMembership == nil {
		return "", "", kernel.InternalError("活跃会员查询依赖未初始化")
	}
	code := strings.TrimSpace(user.UserGroup)
	if code == "" {
		code = usersdto.DefaultUserGroupCode
	}
	endsAt := ""
	groupCode, groupEnd, ok, err := activeMembership(store, user.ID, now)
	if err != nil {
		return "", "", err
	}
	if ok {
		return groupCode, groupEnd, nil
	}
	if user.MembershipUntil != "" {
		if until, err := time.Parse(time.RFC3339, user.MembershipUntil); err == nil && now.Before(until) && code != usersdto.DefaultUserGroupCode {
			endsAt = user.MembershipUntil
		}
	}
	return code, endsAt, nil
}

// AdminSetUserGroup 设置用户基础用户组。
func (svc Service) AdminSetUserGroup(actor usersdto.Actor, userID, groupCode string) (userssvc.AdminSetUserGroupResult, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return userssvc.AdminSetUserGroupResult{}, err
	}
	code := strings.TrimSpace(groupCode)
	if code == "" {
		code = usersdto.DefaultUserGroupCode
	}
	group, err := userssvc.GetUserGroupByCode(store, code)
	if err != nil {
		return userssvc.AdminSetUserGroupResult{}, err
	}
	if group == nil {
		return userssvc.AdminSetUserGroupResult{}, kernel.NotFound("用户组不存在")
	}
	user, ok, err := userssvc.GetUserByID(store, strings.TrimSpace(userID))
	if err != nil {
		return userssvc.AdminSetUserGroupResult{}, err
	}
	if !ok {
		return userssvc.AdminSetUserGroupResult{}, kernel.NotFound("用户不存在")
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.UpdateUserGroupCodeTx(tx, user.ID, group.Code); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "user.set_group", string(audit.TargetTypeUser), user.ID, "设置用户组", map[string]any{"groupCode": group.Code})
	}); err != nil {
		return userssvc.AdminSetUserGroupResult{}, err
	}
	return userssvc.AdminSetUserGroupResult{UserID: user.ID, GroupCode: group.Code}, nil
}

// PublicUserGroupForUser 构造会话公开用户组投影。
func (svc Service) PublicUserGroupForUser(store *gorm.DB, user usersdto.User) (usersdto.PublicUserGroup, error) {
	return ResolvePublicUserGroup(store, user, time.Now().UTC(), svc.deps.ActiveMembership)
}

// ResolvePublicUserGroup 以显式会员解析函数构造公开用户组投影，供 storage 等装配层复用。
// 会员或用户组读取失败显式返回错误，不静默回落默认组。
func ResolvePublicUserGroup(store *gorm.DB, user usersdto.User, now time.Time, activeMembership func(*gorm.DB, string, time.Time) (string, string, bool, error)) (usersdto.PublicUserGroup, error) {
	code, endsAt, err := EffectiveUserGroupCodeWith(store, user, now, activeMembership)
	if err != nil {
		return usersdto.PublicUserGroup{}, err
	}
	group, err := userssvc.GetUserGroupByCode(store, code)
	if err != nil {
		return usersdto.PublicUserGroup{}, err
	}
	if group == nil {
		return usersdto.PublicUserGroup{Code: usersdto.DefaultUserGroupCode, Name: "默认组", BadgeStyle: "none", RatioBasisPoints: 10000, MembershipEndsAt: endsAt}, nil
	}
	return usersdto.PublicUserGroup{
		Code: group.Code, Name: group.Name, BadgeLabel: group.BadgeLabel, BadgeStyle: group.BadgeStyle,
		RatioBasisPoints: group.RatioBasisPoints, MembershipEndsAt: endsAt,
	}, nil
}
