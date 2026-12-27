/** 与后端 authsvc.ValidatePassword 保持一致：至少 8 位且同时包含字母与数字；返回错误文案，合法时返回 null。 */
export function validatePasswordRule(password: string): string | null {
    const value = password.trim();
    if (value.length < 8) return "密码至少 8 位";
    if (!/\p{L}/u.test(value) || !/\p{Nd}/u.test(value)) return "密码需同时包含字母和数字";
    return null;
}
