/** 将手机号格式化为 3-4-4 分段，最多 11 位数字 */
export function formatPhoneInput(value: string) {
    const digits = value.replace(/\D/g, "").slice(0, 11);
    if (digits.length <= 3) return digits;
    if (digits.length <= 7) return `${digits.slice(0, 3)} ${digits.slice(3)}`;
    return `${digits.slice(0, 3)} ${digits.slice(3, 7)} ${digits.slice(7)}`;
}

export function normalizePhoneDigits(value: string) {
    return value.replace(/\s/g, "");
}