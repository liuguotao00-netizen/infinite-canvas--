package auth

import (
	usersdto "mfncanvas/internal/modules/users/dto"

	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// 登录用户 DTO 统一复用 shared/userprincipal，handler 仅保留类型名引用，不再重复定义字段。
type AuthUser = userprincipal.AuthUser
type PublicUserGroup = userprincipal.PublicUserGroup
type UserRole = userprincipal.UserRole

// UserStatus 复用 users/dto 的 canonical 用户状态。
type UserStatus = usersdto.UserStatus
