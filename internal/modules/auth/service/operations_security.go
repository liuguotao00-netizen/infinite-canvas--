package service

import (
	"strings"
	"unicode"
	"unicode/utf8"

	kernel "mfncanvas/internal/platform/kernel"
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
		return "", kernel.BadRequest("手机号格式不正确")
	}
	return phone, nil
}

// isPhoneLikeAccountName 使用与登录一致的手机号归一化规则（剥离可选 +86 前缀及连字符/空白），
// 拦截任何等价于 11 位大陆手机号的用户名，防止注册后触发登录标识歧义。
func isPhoneLikeAccountName(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	candidate := strings.TrimPrefix(trimmed, "+86")
	var digits strings.Builder
	digits.Grow(len(candidate))
	for _, r := range candidate {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == '-' || r == ' ' || r == '\t':
		default:
			return false
		}
	}
	return MainlandPhonePattern.MatchString(digits.String())
}

func ValidateAccountName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", kernel.BadRequest("登录账号不能为空")
	}
	if strings.ContainsAny(name, " \t\r\n") {
		return "", kernel.BadRequest("登录账号不能包含空格")
	}
	length := len([]rune(name))
	if length < 2 || length > 32 {
		return "", kernel.BadRequest("登录账号长度为 2～32 个字符")
	}
	if isPhoneLikeAccountName(name) {
		return "", kernel.BadRequest("登录账号不能为 11 位手机号格式")
	}
	return name, nil
}

// ValidateDisplayName 校验展示昵称：去首尾空白后长度不超过 32 个 UTF-8 字符且不含控制字符；
// allowEmpty 为 false 时要求至少 1 个字符。
func ValidateDisplayName(name string, allowEmpty bool) (string, error) {
	name = strings.TrimSpace(name)
	length := utf8.RuneCountInString(name)
	if !allowEmpty && length < 1 {
		return "", kernel.BadRequest("昵称长度需为 1～32 个字符")
	}
	if length > 32 {
		return "", kernel.BadRequest("昵称长度需为 1～32 个字符")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", kernel.BadRequest("昵称不能包含控制字符")
		}
	}
	return name, nil
}

func ValidatePassword(password string) error {
	password = strings.TrimSpace(password)
	if len(password) < 8 {
		return kernel.NewBusinessError(kernel.ReasonInvalidPassword, "密码至少 8 位")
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
		return kernel.NewBusinessError(kernel.ReasonInvalidPassword, "密码需同时包含字母和数字")
	}
	return nil
}
