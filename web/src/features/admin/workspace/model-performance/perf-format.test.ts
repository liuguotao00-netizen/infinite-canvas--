import { describe, expect, it } from "vitest";

import {
    computeSingleLogTokensPerSec,
    formatCostByCurrencyMap,
    formatCreditsFromMicro,
    formatEstimatedCostMicros,
    formatPerfMs,
    formatTokensCompact,
    formatTokensPerSec,
    normalizePerformanceSeries,
} from "./perf-format";

describe("perf-format", () => {
    it("正确格式化 Token、吞吐率、耗时与多币种成本（credits 使用中文算力点）", () => {
        expect(formatTokensCompact(1_425_000)).toBe("1.43M");
        expect(formatTokensCompact(86_400)).toBe("86.4K");
        expect(formatTokensPerSec(86.24)).toBe("86.2 tok/s");
        expect(formatTokensPerSec(0)).toBe("—");
        expect(formatPerfMs(580)).toBe("580ms");
        expect(formatPerfMs(12_340)).toBe("12.34s");
        expect(formatCreditsFromMicro(12_500_000)).toBe("12.5");
        expect(formatEstimatedCostMicros(12_500_000, "credits")).toBe("12.50 算力点");
        expect(formatCostByCurrencyMap({ USD: 1_250_000, CNY: 8_500_000 })).toBe("¥8.500 + $1.250");
    });

    it("0 请求桶将 successRate、avgFirstTokenMs、avgTokensPerSec 规范化为 null，避免贴地 0 锯齿与误绘 0%/100%", () => {
        const normalized = normalizePerformanceSeries([
            { label: "00:00", requests: 0, successRate: 0, avgFirstTokenMs: 0, avgTokensPerSec: 0 },
            { label: "01:00", requests: 12, successRate: 91.67, avgFirstTokenMs: 420, avgTokensPerSec: 52.3 },
            { label: "02:00", requests: 0, successRate: 100, avgFirstTokenMs: 0, avgTokensPerSec: 0 },
        ]);
        expect(normalized[0]!.successRate).toBeNull();
        expect(normalized[0]!.avgFirstTokenMs).toBeNull();
        expect(normalized[0]!.avgTokensPerSec).toBeNull();
        expect(normalized[1]!.successRate).toBe(91.67);
        expect(normalized[1]!.avgFirstTokenMs).toBe(420);
        expect(normalized[1]!.avgTokensPerSec).toBe(52.3);
        expect(normalized[2]!.successRate).toBeNull();
        expect(normalized[2]!.avgFirstTokenMs).toBeNull();
        expect(normalized[2]!.avgTokensPerSec).toBeNull();
    });

    it("计算单次请求生成速度时剔除 TTFT", () => {
        expect(computeSingleLogTokensPerSec(200, 2500, 500)).toBe(100);
        expect(computeSingleLogTokensPerSec(0, 2500, 500)).toBe(0);
    });
});
