function modelProtocolSupportsTokenBilling(capability?: string, protocol?: string) {
    return capability === "text" || capability === "video" || (capability === "audio" && protocol === "evolink-qwen-audio-tts");
}

export function billingModeSegmentOptions(capability: string, protocol: string) {
    const options: Array<{ label: string; value: string; disabled?: boolean }> = [{ label: "按次", value: "fixed_request" }];
    if (capability === "image") {
        options.push({ label: "图片用量", value: "image_usage" });
    }
    if (capability === "video" || capability === "audio") {
        options.push({ label: "按秒", value: "per_second" });
    }
    options.push({
        label: capability === "video" ? "视频 Token" : "Token",
        value: "token",
        disabled: !modelProtocolSupportsTokenBilling(capability, protocol),
    });
    return options;
}

/** 按计价货币返回统一的售价单位标签；成本价始终以积分计。 */
export function priceCurrencyUnit(currency?: string): string {
    switch (String(currency || "").trim().toUpperCase()) {
        case "USD":
            return "USD";
        case "CNY":
            return "CNY";
        default:
            return "算力点";
    }
}

/** 校验 HH:MM 时钟字符串（allowEndOfDay=true 时允许 24:00），返回当日分钟数，非法返回 null。 */
export function parseTokenPriceClock(value?: string, allowEndOfDay = false): number | null {
    const text = String(value || "").trim();
    const match = /^(\d{2}):(\d{2})$/.exec(text);
    if (!match) return null;
    const hour = Number(match[1]);
    const minute = Number(match[2]);
    if (minute < 0 || minute > 59 || hour < 0) return null;
    const total = hour * 60 + minute;
    if (total > 24 * 60 || (total === 24 * 60 && !allowEndOfDay) || (hour === 24 && minute !== 0)) {
        return null;
    }
    return total;
}

type TokenPriceRuleLike = {
    enabled?: boolean;
    weekdays?: number[];
    start?: string;
    end?: string;
};

/** 按东八区（Asia/Shanghai）当前时间计算命中的第一条分时规则索引（未命中返回 -1）。 */
export function findActiveTokenPriceRuleIndex(rules: TokenPriceRuleLike[] | undefined, now = new Date()): number {
    if (!Array.isArray(rules) || !rules.length) return -1;
    const shanghaiMs = now.getTime() + 8 * 60 * 60 * 1000;
    const shanghai = new Date(shanghaiMs);
    const weekday = shanghai.getUTCDay() === 0 ? 7 : shanghai.getUTCDay();
    const minute = shanghai.getUTCHours() * 60 + shanghai.getUTCMinutes();
    for (let i = 0; i < rules.length; i += 1) {
        const rule = rules[i];
        if (!rule || rule.enabled === false) continue;
        if (!Array.isArray(rule.weekdays) || !rule.weekdays.includes(weekday)) continue;
        const start = parseTokenPriceClock(rule.start, false);
        const end = parseTokenPriceClock(rule.end, true);
        if (start === null || end === null || end <= start) continue;
        if (minute >= start && minute < end) return i;
    }
    return -1;
}

/** 判断价格档的必填售价字段是否已填写（允许显式填 0 表示免费）。 */
export function tierSalePriceReady(
    billingMode: string,
    isVideo: boolean,
    tier: Record<string, unknown> | undefined,
): boolean {
    if (!tier) return false;
    const isNum = (value: unknown) => typeof value === "number" && Number.isFinite(value) && value >= 0;
    if (billingMode === "image_usage") {
        const tiers = Array.isArray(tier.imageOutputTiers) ? tier.imageOutputTiers : [];
        return isNum(tier.imageInputPrice) && tiers.length > 0 && tiers.every((item) => isNum((item as Record<string, unknown>)?.unitPrice));
    }
    if (billingMode === "token") {
        if (isVideo) return isNum(tier.outputTokenPrice);
        return isNum(tier.inputTokenPrice) && isNum(tier.outputTokenPrice);
    }
    return isNum(tier.unitPrice);
}

/** 判断价档的必需成本价是否已填写完整（统一价线路可只有成本档而没有渠道销售价）。 */
export function tierCostReady(
    billingMode: string,
    isVideo: boolean,
    tier: Record<string, unknown> | undefined,
): boolean {
    if (!tier || tier.costConfigured !== true) return false;
    const isPositive = (value: unknown) => typeof value === "number" && Number.isFinite(value) && value > 0;
    const isNonNegative = (value: unknown) => typeof value === "number" && Number.isFinite(value) && value >= 0;
    if (billingMode === "image_usage") {
        const tiers = Array.isArray(tier.costImageOutputTiers) ? tier.costImageOutputTiers : [];
        if (tiers.length === 0 || !tiers.every((item) => isNonNegative((item as Record<string, unknown>)?.unitPrice))) return false;
        return isPositive(tier.costImageInputPrice) || tiers.some((item) => isPositive((item as Record<string, unknown>)?.unitPrice));
    }
    if (billingMode === "token") {
        if (isVideo) return isPositive(tier.costOutputTokenPrice);
        return isPositive(tier.costInputTokenPrice) || isPositive(tier.costOutputTokenPrice);
    }
    return isPositive(tier.costUnitPrice);
}