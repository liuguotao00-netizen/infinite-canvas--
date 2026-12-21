import { describe, expect, it } from "vitest";

import { formatRedeemCredits, parseRedeemCreditsInput } from "./credits-input";

describe("parseRedeemCreditsInput", () => {
    it("将整数算力点精确换算为整数微积分", () => {
        expect(parseRedeemCreditsInput("10")).toEqual({ ok: true, amountMicrocredits: 10_000_000 });
        expect(parseRedeemCreditsInput(" 1 ")).toEqual({ ok: true, amountMicrocredits: 1_000_000 });
        expect(parseRedeemCreditsInput("0.000001")).toEqual({ ok: true, amountMicrocredits: 1 });
    });

    it("小数换算不产生浮点精度误差", () => {
        expect(parseRedeemCreditsInput("0.1")).toEqual({ ok: true, amountMicrocredits: 100_000 });
        expect(parseRedeemCreditsInput("1.5")).toEqual({ ok: true, amountMicrocredits: 1_500_000 });
        expect(parseRedeemCreditsInput("0.300000")).toEqual({ ok: true, amountMicrocredits: 300_000 });
        expect(parseRedeemCreditsInput("123.456789")).toEqual({ ok: true, amountMicrocredits: 123_456_789 });
    });

    it("接受上限 1,000,000,000 算力并拒绝超限", () => {
        expect(parseRedeemCreditsInput("1000000000")).toEqual({ ok: true, amountMicrocredits: 1_000_000_000_000_000 });
        expect(parseRedeemCreditsInput("1000000000.000001").ok).toBe(false);
    });

    it("拒绝空值、非正数、非法格式与超过 6 位小数", () => {
        for (const raw of ["", "  ", "0", "0.0", "0.000000"]) {
            expect(parseRedeemCreditsInput(raw).ok).toBe(false);
        }
        for (const raw of ["abc", "-1", "1e3", ".5", "1.", "1.2.3", "1,000"]) {
            expect(parseRedeemCreditsInput(raw).ok).toBe(false);
        }
        expect(parseRedeemCreditsInput("0.0000001")).toEqual({ ok: false, error: "算力点最多支持 6 位小数" });
    });
});

describe("formatRedeemCredits", () => {
    it("按 1 算力 = 1,000,000 微积分展示并支持大数乘积", () => {
        expect(formatRedeemCredits(10_000_000)).toBe("10");
        expect(formatRedeemCredits(1_500_000)).toBe("1.5");
        expect(formatRedeemCredits(1)).toBe("0.000001");
        expect(formatRedeemCredits(1_000_000_000_000_000)).toBe("1,000,000,000");
        expect(formatRedeemCredits(5_000_000_000_000_000_000n)).toBe("5,000,000,000,000");
    });
});
