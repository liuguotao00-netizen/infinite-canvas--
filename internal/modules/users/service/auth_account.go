package service

import (
	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
)

// 认证模块需要的角色、状态与默认用户组常量；以字符串形式暴露，避免跨模块引用 model 类型。
const (
	AuthRoleGuest        = string(usersdto.UserRoleGuest)
	AuthRoleUser         = string(usersdto.UserRoleUser)
	AuthRoleAdmin        = string(usersdto.UserRoleAdmin)
	AuthStatusActive     = string(usersdto.UserStatusActive)
	AuthStatusBan        = string(usersdto.UserStatusBan)
	DefaultUserGroupCode = usersdto.DefaultUserGroupCode
)

// AuthAccount 是 auth 模块所需的账号档案投影，包含凭据哈希等敏感字段，仅供认证/会话/安全用例使用。
type AuthAccount struct {
	ID                string
	Username          string
	DisplayName       string
	Password          string
	Phone             string
	AvatarURL         string
	Role              string
	UserGroup         string
	MembershipUntil   string
	WechatID          string
	Status            string
	LastLoginAt       string
	PasswordUpdatedAt string
	Extra             string
	CreatedAt         string
	UpdatedAt         string
}

// AuthAccountFromModel 将用户持久化模型投影为认证账号 DTO。
func AuthAccountFromModel(user usersdto.User) AuthAccount {
	return AuthAccount{
		ID:                user.ID,
		Username:          user.Username,
		DisplayName:       user.DisplayName,
		Password:          user.Password,
		Phone:             user.Phone,
		AvatarURL:         user.AvatarURL,
		Role:              string(user.Role),
		UserGroup:         user.UserGroup,
		MembershipUntil:   user.MembershipUntil,
		WechatID:          user.WechatID,
		Status:            string(user.Status),
		LastLoginAt:       user.LastLoginAt,
		PasswordUpdatedAt: user.PasswordUpdatedAt,
		Extra:             user.Extra,
		CreatedAt:         user.CreatedAt,
		UpdatedAt:         user.UpdatedAt,
	}
}

func (account AuthAccount) toModel() usersdto.User {
	return usersdto.User{
		ID:                account.ID,
		Username:          account.Username,
		DisplayName:       account.DisplayName,
		Password:          account.Password,
		Phone:             account.Phone,
		AvatarURL:         account.AvatarURL,
		Role:              usersdto.UserRole(account.Role),
		UserGroup:         account.UserGroup,
		MembershipUntil:   account.MembershipUntil,
		WechatID:          account.WechatID,
		Status:            usersdto.UserStatus(account.Status),
		LastLoginAt:       account.LastLoginAt,
		PasswordUpdatedAt: account.PasswordUpdatedAt,
		Extra:             account.Extra,
		CreatedAt:         account.CreatedAt,
		UpdatedAt:         account.UpdatedAt,
	}
}

func FindAuthAccountByID(db *gorm.DB, id string) (AuthAccount, bool, error) {
	user, ok, err := usersrepository.NewStore(db).GetUserByID(id)
	if err != nil || !ok {
		return AuthAccount{}, ok, err
	}
	return AuthAccountFromModel(user), true, nil
}

func FindAuthAccountByUsername(db *gorm.DB, username string) (AuthAccount, bool, error) {
	user, ok, err := usersrepository.NewStore(db).GetUserByUsername(username)
	if err != nil || !ok {
		return AuthAccount{}, ok, err
	}
	return AuthAccountFromModel(user), true, nil
}

func FindAuthAccountByPhone(db *gorm.DB, phone string) (AuthAccount, bool, error) {
	user, ok, err := usersrepository.NewStore(db).GetUserByPhone(phone)
	if err != nil || !ok {
		return AuthAccount{}, ok, err
	}
	return AuthAccountFromModel(user), true, nil
}

// CreateAuthAccount 仅用于新建账号；已存在账号必须走显式列更新。
func CreateAuthAccount(db *gorm.DB, account AuthAccount) (AuthAccount, error) {
	item := account.toModel()
	if err := usersrepository.NewStore(db).CreateUser(item); err != nil {
		return AuthAccount{}, err
	}
	return AuthAccountFromModel(item), nil
}

// UpdateAuthAccountFields 按显式字段集合更新账号，禁止全字段 Save 覆盖并发写入。
func UpdateAuthAccountFields(db *gorm.DB, id string, fields map[string]any) error {
	return usersrepository.NewStore(db).UpdateUserProfile(id, fields)
}

// UpdateAuthAccountLastLogin 仅更新最后登录时间。
func UpdateAuthAccountLastLogin(db *gorm.DB, id, now string) error {
	return usersrepository.NewStore(db).UpdateUserLastLogin(id, now)
}

func DeleteAuthAccount(db *gorm.DB, id string) error {
	return usersrepository.NewStore(db).DeleteUser(id)
}

func HasAdminAccount(db *gorm.DB) (bool, error) {
	return usersrepository.NewStore(db).HasAdmin()
}

// CountActiveAdminsExcept 统计除指定用户外的可用管理员数量。
func CountActiveAdminsExcept(db *gorm.DB, excludeUserID string) (int64, error) {
	return usersrepository.NewStore(db).CountActiveAdminsExcept(excludeUserID)
}

// UserGroupExists 判断指定 code 的用户组是否存在。
func UserGroupExists(db *gorm.DB, code string) (bool, error) {
	group, err := usersrepository.NewStore(db).GetUserGroupByCode(code)
	if err != nil {
		return false, err
	}
	return group != nil, nil
}

func UpdateAuthAccountPassword(db *gorm.DB, id, hash, now string) error {
	return usersrepository.NewStore(db).UpdateUserPassword(id, hash, now)
}

func UpdateAuthAccountPhone(db *gorm.DB, id, phone, now string) error {
	return usersrepository.NewStore(db).UpdateUserPhone(id, phone, now)
}

// UpdateAuthAccountDisplayName 仅更新用户展示昵称与更新时间，允许重名且不修改唯一登录 username。
func UpdateAuthAccountDisplayName(db *gorm.DB, id, displayName, now string) error {
	return usersrepository.NewStore(db).UpdateUserDisplayName(id, displayName, now)
}

// MaskPhone 输出脱敏手机号，沿用用户模块的统一规则。
func MaskPhone(phone string) string {
	return usersdto.MaskPhone(phone)
}

// AuthAccountsByIDs 批量返回账号档案投影，供日志展示等只读场景使用。
func AuthAccountsByIDs(db *gorm.DB, ids []string) (map[string]AuthAccount, error) {
	users, err := usersrepository.NewStore(db).UsersByIDs(ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]AuthAccount, len(users))
	for id, user := range users {
		out[id] = AuthAccountFromModel(user)
	}
	return out, nil
}
