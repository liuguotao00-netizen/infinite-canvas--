package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	"strings"
	"unicode"
)

func NormalizePhone(phone string) (string, error) {
	phone = strings.TrimSpace(phone)
	phone = strings.TrimPrefix(phone, "+86")
	phone = strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, phone)
	if !MainlandPhonePattern.MatchString(phone) {
		return "", settingssvc.SafeMessageError{Message: "手机号格式不正确"}
	}
	return phone, nil
}

func ValidateAccountName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", settingssvc.SafeMessageError{Message: "昵称不能为空"}
	}
	if strings.ContainsAny(name, " \t\r\n") {
		return "", settingssvc.SafeMessageError{Message: "昵称不能包含空格"}
	}
	length := len([]rune(name))
	if length < 2 || length > 32 {
		return "", settingssvc.SafeMessageError{Message: "昵称长度为 2～32 个字符"}
	}
	return name, nil
}

func ValidatePassword(password string) error {
	password = strings.TrimSpace(password)
	if len(password) < 8 {
		return settingssvc.SafeMessageError{Message: "密码至少 8 位"}
	}
	var hasLetter, hasDigit bool
	for _, r := range password {
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return settingssvc.SafeMessageError{Message: "密码需同时包含字母和数字"}
	}
	return nil
}
