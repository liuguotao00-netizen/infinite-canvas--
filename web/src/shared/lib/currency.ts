/**
 * 将以分为单位的整数金额按币种格式化为可读字符串。
 * USD -> $10.00；CNY（或未指定）-> ¥10.00；其他币种 -> 10.00 <CODE>。
 */
export function formatCurrencyFen(amountFen?: number | null, currency?: string | null): string {
    const cents = typeof amountFen === "number" && Number.isFinite(amountFen) ? amountFen : 0;
    const major = (cents / 100).toFixed(2);
    const code = (currency || "CNY").trim().toUpperCase();
    if (code === "USD") return `$${major}`;
    if (code === "CNY" || code === "") return `¥${major}`;
    return `${major} ${code}`;
}
