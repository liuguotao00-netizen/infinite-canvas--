const MICRO_UNIT = 1_000_000;

/** 紧凑格式化 Token 数量（例如 1420500 -> 1.42M）。 */
export function formatTokensCompact(value: number): string {
    if (!Number.isFinite(value) || value <= 0) return "0";
    if (value >= 1_000_000_000) return `${(value / 1_000_000_000).toFixed(2)}B`;
    if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(2)}M`;
    if (value >= 1_000) return `${(value / 1_000).toFixed(1)}K`;
    return String(Math.round(value));
}

/** 格式化输出吞吐速率（tok/s）。 */
export function formatTokensPerSec(value: number): string {
    if (!Number.isFinite(value) || value <= 0) return "—";
    return `${value.toFixed(1)} tok/s`;
}

/** 格式化耗时（ms 或 s）。 */
export function formatPerfMs(ms: number): string {
    if (!Number.isFinite(ms) || ms <= 0) return "—";
    if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`;
    return `${Math.round(ms)}ms`;
}

/** 将微算力点格式化为可读算力点数值。 */
export function formatCreditsFromMicro(micro: number): string {
    if (!Number.isFinite(micro) || micro <= 0) return "0";
    const credits = micro / MICRO_UNIT;
    if (credits >= 1000) return credits.toLocaleString("zh-CN", { maximumFractionDigits: 1 });
    return credits.toFixed(credits >= 10 ? 2 : 3).replace(/\.?0+$/, "");
}

/** 将微成本（1e6 为 1 单位币种）格式化为多币种金额串；credits 使用中文单位「算力点」。 */
export function formatEstimatedCostMicros(micros: number, currency?: string): string {
    if (!Number.isFinite(micros) || micros <= 0) return "—";
    const cur = (currency || "").trim().toUpperCase();
    const amount = micros / MICRO_UNIT;
    const decimals = amount >= 10 ? 2 : amount >= 0.1 ? 3 : 4;
    if (cur === "CREDITS") {
        return `${amount.toFixed(decimals)} 算力点`;
    }
    const prefix = cur === "USD" ? "$" : cur === "CNY" ? "¥" : cur ? `${cur} ` : "";
    return `${prefix}${amount.toFixed(decimals)}`;
}

/**
 * 规范化性能趋势分桶序列：0 请求桶将 successRate、avgFirstTokenMs、avgTokensPerSec 均置为 null，
 * 避免左图误导性绘制 0%/100% 以及右图在无流量时段贴地产生 0 锯齿。
 */
export function normalizePerformanceSeries<
    T extends { requests: number; successRate: number; avgFirstTokenMs?: number; avgTokensPerSec?: number },
>(
    series: T[],
): Array<
    Omit<T, "successRate" | "avgFirstTokenMs" | "avgTokensPerSec"> & {
        successRate: number | null;
        avgFirstTokenMs: number | null;
        avgTokensPerSec: number | null;
    }
> {
    return series.map((bucket) => ({
        ...bucket,
        successRate: bucket.requests > 0 ? bucket.successRate : null,
        avgFirstTokenMs: bucket.requests > 0 && (bucket.avgFirstTokenMs ?? 0) > 0 ? bucket.avgFirstTokenMs ?? null : null,
        avgTokensPerSec: bucket.requests > 0 && (bucket.avgTokensPerSec ?? 0) > 0 ? bucket.avgTokensPerSec ?? null : null,
    }));
}

/** 汇总多币种上游估算成本为紧凑展示文本。 */
export function formatCostByCurrencyMap(map?: Record<string, number>): string {
    if (!map) return "—";
    const entries = Object.entries(map)
        .filter(([, value]) => Number.isFinite(value) && value > 0)
        .sort(([a], [b]) => a.localeCompare(b));
    if (entries.length === 0) return "—";
    return entries.map(([cur, value]) => formatEstimatedCostMicros(value, cur)).join(" + ");
}

/** 计算单次流式请求的真实输出速度（tok/s），剔除首字等待时间。 */
export function computeSingleLogTokensPerSec(outputTokens: number, durationMs: number, firstTokenMs?: number): number {
    if (!Number.isFinite(outputTokens) || outputTokens <= 0) return 0;
    if (!Number.isFinite(durationMs) || durationMs <= 0) return 0;
    const ttft = firstTokenMs && firstTokenMs > 0 && firstTokenMs < durationMs ? firstTokenMs : 0;
    const genMs = Math.max(durationMs - ttft, 1);
    return Math.round((outputTokens * 1000 / genMs) * 10) / 10;
}
