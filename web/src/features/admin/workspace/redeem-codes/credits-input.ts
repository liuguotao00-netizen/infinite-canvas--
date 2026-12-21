import { ADMIN_CREDIT_SCALE, MAX_TOPUP_CREDITS_MICROCREDITS } from "@/shared/constant/credits";

type RedeemCreditsInputResult = { ok: true; amountMicrocredits: number } | { ok: false; error: string };

/**
 * 将管理员输入的算力点十进制字符串精确换算为整数微积分。
 * 仅接受大于 0、最多 6 位小数的算力点数，全程用字符串 + BigInt 计算，避免浮点乘法精度误差。
 */
export function parseRedeemCreditsInput(raw: string | null | undefined): RedeemCreditsInputResult {
    const text = String(raw ?? "").trim();
    if (!text) return { ok: false, error: "请填写额度" };
    if (!/^\d+(?:\.\d+)?$/.test(text)) return { ok: false, error: "请输入正确的算力点数" };

    const [integerPart, decimalPart = ""] = text.split(".");
    if (decimalPart.length > 6) return { ok: false, error: "算力点最多支持 6 位小数" };

    const normalizedInteger = integerPart.replace(/^0+(?=\d)/, "");
    const microText = `${normalizedInteger}${decimalPart.padEnd(6, "0")}`;
    let micro: bigint;
    try {
        micro = BigInt(microText);
    } catch {
        return { ok: false, error: "请输入正确的算力点数" };
    }

    if (micro <= 0n) return { ok: false, error: "兑换额度必须大于 0" };
    if (micro > BigInt(MAX_TOPUP_CREDITS_MICROCREDITS)) {
        return { ok: false, error: "兑换额度超出上限（最多 1,000,000,000 算力）" };
    }

    const amountMicrocredits = Number(micro);
    if (!Number.isSafeInteger(amountMicrocredits)) {
        return { ok: false, error: "兑换额度超出安全整数范围" };
    }
    return { ok: true, amountMicrocredits };
}

/** 精确格式化微积分为算力点数文本（支持 BigInt 大数，最多保留 6 位小数）。 */
export function formatRedeemCredits(micro: bigint | number): string {
    const value = typeof micro === "bigint" ? micro : BigInt(Math.trunc(Number.isFinite(micro) ? micro : 0));
    const negative = value < 0n;
    const abs = negative ? -value : value;
    const scale = BigInt(ADMIN_CREDIT_SCALE);
    const whole = abs / scale;
    const fraction = abs % scale;
    const fractionText = fraction === 0n ? "" : `.${fraction.toString().padStart(6, "0").replace(/0+$/, "")}`;
    return `${negative ? "-" : ""}${whole.toLocaleString("zh-CN")}${fractionText}`;
}
