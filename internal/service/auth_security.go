package service

import (
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// SetupPassword 登录用户设置或修改密码；成功后吊销其他会话，保留 keepSessionID。
func SetupPassword(userID string, password string, currentPassword string, keepSessionID string) error {
	if err := ValidatePassword(password); err != nil {
		return err
	}
	user, ok, err := repository.GetUserByID(userID)
	if err != nil || !ok {
		return safeMessageError{message: "用户不存在"}
	}
	if user.Password != "" {
		if strings.TrimSpace(currentPassword) == "" {
			return safeMessageError{message: "请输入当前密码"}
		}
		if compareBcrypt(user.Password, currentPassword) != nil {
			return safeMessageError{message: "当前密码错误"}
		}
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	if err := repository.UpdateUserPassword(user.ID, hash, now()); err != nil {
		return err
	}
	_ = RevokeUserSessions(user.ID, keepSessionID)
	return nil
}

// BindPhone 绑定或更换手机号。已绑定手机时需先校验原手机验证码（reset 场景）。
func BindPhone(userID string, newPhone string, newCode string, oldCode string) error {
	newPhone, err := NormalizePhone(newPhone)
	if err != nil {
		return err
	}
	user, ok, err := repository.GetUserByID(userID)
	if err != nil || !ok {
		return safeMessageError{message: "用户不存在"}
	}
	if existing, taken, err := repository.GetUserByPhone(newPhone); err != nil {
		return err
	} else if taken && existing.ID != userID {
		return safeMessageError{message: "手机号已被其他账号使用"}
	}
	if strings.TrimSpace(user.Phone) != "" {
		if err := verifySmsCodeOneShot(model.SceneReset, user.Phone, oldCode); err != nil {
			return safeMessageError{message: "原手机号验证码错误或已过期"}
		}
	}
	if err := verifySmsCodeOneShot(model.SceneBind, newPhone, newCode); err != nil {
		return err
	}
	return repository.UpdateUserPhone(user.ID, newPhone, now())
}

// DeleteAccount 注销账号：验证码确认后禁用并释放手机号。
func DeleteAccount(userID string, code string) error {
	user, ok, err := repository.GetUserByID(userID)
	if err != nil || !ok {
		return safeMessageError{message: "用户不存在"}
	}
	if strings.TrimSpace(user.Phone) == "" {
		return safeMessageError{message: "请先绑定手机号后再注销"}
	}
	if err := verifySmsCodeOneShot(model.SceneReset, user.Phone, code); err != nil {
		return err
	}
	user.Status = model.UserStatusBan
	user.Phone = ""
	user.Username = user.Username + "_deleted_" + user.ID[len(user.ID)-6:]
	user.Password = ""
	user.UpdatedAt = now()
	if _, err := repository.SaveUser(user); err != nil {
		return err
	}
	return RevokeUserSessions(user.ID, "")
}
