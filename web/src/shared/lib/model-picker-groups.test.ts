import { describe, expect, test } from "vitest";

import { defaultConfig, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";
import { groupPickerOptions, pickBestAvailability, type PickerOptionLike } from "@/shared/lib/model-picker-groups";

describe("model-picker-groups", () => {
    test("系统渠道按 displayName 跨渠道聚合为一级产品组并按 displayGroupOrder 排序", () => {
        const config: AiConfig = {
            ...defaultConfig,
            displayGroupOrder: ["Veo 3", "GPT-4o"],
        };
        const options: PickerOptionLike[] = [
            {
                key: "remote:ch-b::gpt-4o",
                model: "gpt-4o",
                displayName: "GPT-4o",
                channelId: "ch-b",
                channelName: "",
                channelLabel: "备用线路",
                sortOrder: 2,
                availability: {
                    rate24h: 0.91,
                    sampleCount24h: 20,
                    trend7d: [],
                    recentResults: [true, false, true],
                    dataState: "ready",
                    computedAt: "2026-01-01T00:00:00Z",
                },
            },
            {
                key: "remote:ch-a::gpt-4o",
                model: "gpt-4o",
                displayName: "GPT-4o",
                channelId: "ch-a",
                channelName: "",
                channelLabel: "主力线路",
                sortOrder: 1,
                availability: {
                    rate24h: 0.99,
                    sampleCount24h: 50,
                    trend7d: [],
                    recentResults: [true, true, true],
                    dataState: "ready",
                    computedAt: "2026-01-01T00:00:00Z",
                },
            },
            {
                key: "remote:ch-c::veo-3",
                model: "veo-3",
                displayName: "Veo 3",
                channelId: "ch-c",
                channelName: "",
                channelLabel: "官方直连",
                sortOrder: 0,
            },
            {
                key: "remote:ch-d::misc-1",
                model: "misc-1",
                displayName: "",
                channelId: "ch-d",
                channelName: "",
                channelLabel: "其他",
                sortOrder: 0,
            },
        ];

        const groups = groupPickerOptions(config, options);
        expect(groups.map((g) => g.label)).toEqual(["Veo 3", "GPT-4o", "未分类"]);
        expect(groups[1]?.options.map((o) => o.channelLabel)).toEqual(["主力线路", "备用线路"]);
        expect(groups[1]?.bestAvailability?.rate24h).toBe(0.99);
    });

    test("逻辑模型模式平滑兼容", () => {
        const options: PickerOptionLike[] = [
            {
                key: `remote:${PUBLIC_LOGICAL_CHANNEL_ID}::smart-image`,
                model: "smart-image",
                label: "智能生图",
                channelId: PUBLIC_LOGICAL_CHANNEL_ID,
                channelName: "",
            },
        ];
        const groups = groupPickerOptions(defaultConfig, options);
        expect(groups).toHaveLength(1);
        expect(groups[0]?.kind).toBe("logical");
        expect(groups[0]?.options[0]?.model).toBe("smart-image");
    });

    test("pickBestAvailability 优先 ready 且成功率更高的线路", () => {
        const best = pickBestAvailability([
            {
                key: "a",
                model: "m",
                channelName: "",
                availability: { rate24h: null, sampleCount24h: 3, trend7d: [], recentResults: [true, true, true], dataState: "insufficient", computedAt: "" },
            },
            {
                key: "b",
                model: "m",
                channelName: "",
                availability: { rate24h: 0.96, sampleCount24h: 15, trend7d: [], recentResults: [true], dataState: "ready", computedAt: "" },
            },
        ]);
        expect(best?.dataState).toBe("ready");
        expect(best?.rate24h).toBe(0.96);
    });
});
