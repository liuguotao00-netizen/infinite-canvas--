import { describe, expect, test } from "vitest";

import {
    replaceAdViolationTerm,
    scanAdCompliance,
    scanSellingPointsCompliance,
    type AdViolation,
    type AdViolationCategory,
} from "./ad-compliance";

describe("ad-compliance 广告法词检", () => {
    test("空文本与合规描述返回空数组", () => {
        expect(scanAdCompliance("")).toEqual([]);
        expect(scanAdCompliance("轻盈磨砂铝壳，单手可握，日常通勤便携好物")).toEqual([]);
    });

    test("最长匹配去重且高风险优先于中风险", () => {
        const violations: AdViolation[] = scanAdCompliance(
            "最后一天活动！全网最低价，100%天然成分，体验立竿见影",
        );
        const terms = violations.map((item) => item.term);
        // 「全网最低价」应折叠掉子串「全网最低」与「最低价」；「100%天然」应折叠掉「100%」
        expect(terms).toContain("全网最低价");
        expect(terms).not.toContain("最低价");
        expect(terms).not.toContain("全网最低");
        expect(terms).toContain("100%天然");
        expect(terms).not.toContain("100%");
        expect(terms).toContain("立竿见影");
        expect(terms).toContain("最后一天");

        // 所有 high 应排在 med 之前
        const firstMedIdx = violations.findIndex((item) => item.severity === "med");
        const lastHighIdx = violations.map((item) => item.severity).lastIndexOf("high");
        expect(lastHighIdx).toBeGreaterThanOrEqual(0);
        expect(firstMedIdx).toBeGreaterThan(lastHighIdx);

        const categories = new Set<AdViolationCategory>(violations.map((item) => item.category));
        expect(categories).toEqual(new Set(["绝对化用语", "医疗/虚假功效", "需认证宣称", "虚假紧迫"]));
    });

    test("常见风险词提供一键安全替换建议，高危医疗禁词支持无 replacement 建议", () => {
        const hits = scanAdCompliance("全网最好的顶级护肤霜，100%纯棉，还能根治和抗癌");
        const byTerm = new Map(hits.map((item) => [item.term, item]));
        expect(byTerm.get("最好")?.replacement).toBe("出众");
        expect(byTerm.get("顶级")?.replacement).toBe("高阶");
        expect(byTerm.get("100%")?.replacement).toBe("高比例");
        expect(byTerm.get("根治")?.replacement).toBe("舒缓改善");
        expect(byTerm.get("抗癌")?.replacement).toBeUndefined();
    });

    test("scanSellingPointsCompliance 仅返回违规条目并保留原始索引", () => {
        const results = scanSellingPointsCompliance([
            "304 不锈钢内胆，保温约 12 小时",
            "全网最低价，错过不再有",
            "单手开盖设计",
            "纯天然植萃配方，温和舒缓",
        ]);
        expect(results).toHaveLength(2);
        expect(results[0]?.index).toBe(1);
        expect(results[0]?.violations.map((item) => item.term)).toEqual(["全网最低价", "错过不再有"]);
        expect(results[1]?.index).toBe(3);
        expect(results[1]?.violations.map((item) => item.term)).toEqual(["纯天然"]);
    });

    test("replaceAdViolationTerm 支持默认词典替换、自定义替换以及删除无替换建议的高危词", () => {
        expect(replaceAdViolationTerm("这是最好的选择，也是最好用的款式", "最好")).toBe(
            "这是出众的选择，也是出众用的款式",
        );
        expect(replaceAdViolationTerm("全网最低价限时抢购", "全网最低价")).toBe("诚意好价限时抢购");
        expect(replaceAdViolationTerm("100%原生木浆", "100%", "高纯度")).toBe("高纯度原生木浆");
        expect(replaceAdViolationTerm("宣称抗癌功效", "抗癌")).toBe("宣称功效");
        expect(replaceAdViolationTerm("保持原文", "")).toBe("保持原文");
    });
});
