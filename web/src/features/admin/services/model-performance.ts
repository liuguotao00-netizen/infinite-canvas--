import { apiGet } from "@/shared/api/client";

export type ModelPerformanceWindow = "1h" | "24h" | "7d" | "30d" | "custom";

type ModelPerformanceSummary = {
    totalRequests: number;
    succeededRequests: number;
    failedRequests: number;
    successRate: number;
    avgDurationMs: number;
    p95DurationMs: number;
    avgFirstTokenMs: number;
    p95FirstTokenMs: number;
    ttftSampleCount: number;
    avgTokensPerSec: number;
    rpm: number;
    tpm: number;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number;
    cacheWriteTokens: number;
    totalTokens: number;
    cacheHitRate: number;
    failoverRequests: number;
    estimatedCostByCurrency: Record<string, number>;
    settledCreditsMicrocredits: number;
};

export type ModelPerformanceBucket = {
    bucketEpoch: number;
    label: string;
    requests: number;
    succeeded: number;
    failed: number;
    successRate: number;
    avgDurationMs: number;
    avgFirstTokenMs: number;
    avgTokensPerSec: number;
    totalTokens: number;
    cachedTokens: number;
    cacheHitRate: number;
    failoverRequests: number;
    settledCreditsMicrocredits: number;
};

export type ModelPerformanceRow = {
    channelId: string;
    channelName: string;
    model: string;
    capability: string;
    requests: number;
    succeeded: number;
    failed: number;
    successRate: number;
    avgDurationMs: number;
    p95DurationMs: number;
    avgFirstTokenMs: number;
    p95FirstTokenMs: number;
    avgTokensPerSec: number;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number;
    cacheWriteTokens: number;
    totalTokens: number;
    cacheHitRate: number;
    failoverRequests: number;
    estimatedCostMicros: number;
    currency: string;
    settledCreditsMicrocredits: number;
};

type ModelPerformanceReport = {
    window: ModelPerformanceWindow;
    from: string;
    to: string;
    bucketSeconds: number;
    summary: ModelPerformanceSummary;
    series: ModelPerformanceBucket[];
    rows: ModelPerformanceRow[];
};

type ModelPerformanceQueryParams = {
    window: ModelPerformanceWindow;
    from?: string;
    to?: string;
    capability?: string;
    channelId?: string;
    model?: string;
};

export async function fetchAdminModelPerformance(
    params: ModelPerformanceQueryParams,
    signal?: AbortSignal,
): Promise<ModelPerformanceReport> {
    const query = new URLSearchParams();
    if (params.window === "custom" && params.from && params.to) {
        query.set("from", params.from);
        query.set("to", params.to);
    } else {
        query.set("window", params.window);
    }
    if (params.capability && params.capability !== "all") query.set("capability", params.capability);
    if (params.channelId) query.set("channelId", params.channelId);
    if (params.model?.trim()) query.set("model", params.model.trim());
    try {
        const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
        if (tz) query.set("tz", tz);
    } catch {
        // 忽略环境不支持时区探测
    }
    return apiGet<ModelPerformanceReport>(`/api/admin/analytics/model-performance?${query.toString()}`, undefined, signal);
}
