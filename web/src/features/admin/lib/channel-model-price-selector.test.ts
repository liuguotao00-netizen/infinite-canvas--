import { describe, expect, test } from "vitest";

import type { TierForm } from "@/features/admin/types/admin-model-editor";
import { priceSelectorIssueMessages } from "./channel-model-price-selector";

function tierWithSelector(selector: Record<string, string>): TierForm {
    return {
        name: "测试档",
        billingMode: "per_second",
        enabled: true,
        priceConfigured: true,
        selector,
    } as TierForm;
}

describe("priceSelectorIssueMessages 视频价档与后端契约对齐", () => {
    test("2K/4K/1080P 与能力列表大小写归一化一致，不再误禁保存，且能检出大小写重复价档", () => {
        const cap = {
            video: {
                operations: ["text_to_video"],
                resolutions: ["720p", "1080p", "2K", "4k"],
                ratios: ["16:9", "9:16"],
            },
        };

        expect(
            priceSelectorIssueMessages({
                capability: "video",
                capabilityConfig: cap,
                tiers: [
                    tierWithSelector({ vquality: "2k" }),
                    tierWithSelector({ vquality: "4K" }),
                    tierWithSelector({ vquality: "1080P" }),
                ],
            }),
        ).toEqual([]);

        const duplicateIssues = priceSelectorIssueMessages({
            capability: "video",
            capabilityConfig: cap,
            tiers: [tierWithSelector({ vquality: "2K" }), tierWithSelector({ vquality: "2k" })],
        });
        expect(duplicateIssues).toHaveLength(1);
        expect(duplicateIssues[0]).toContain("重复或同优先级重叠");
    });

    test("校验 fpsBand、videoGenerateAudio 与 fixedScreenSpec", () => {
        const enhanceCap = {
            video: {
                operations: ["enhance"],
                resolutions: ["1080p", "4k"],
                processing: { fpsPolicy: "user_select", fpsOptions: [24, 30, 60] },
            },
        };

        expect(
            priceSelectorIssueMessages({
                capability: "video",
                capabilityConfig: enhanceCap,
                tiers: [
                    tierWithSelector({ operation: "enhance", fpsBand: "le30" }),
                    tierWithSelector({ operation: "enhance", fpsBand: "le60" }),
                ],
            }),
        ).toEqual([]);

        const fpsIssues = priceSelectorIssueMessages({
            capability: "video",
            capabilityConfig: enhanceCap,
            tiers: [
                tierWithSelector({ operation: "enhance", fpsBand: "le120" }),
                tierWithSelector({ operation: "enhance", fpsBand: "invalid", videoGenerateAudio: "yes" }),
            ],
        });
        expect(fpsIssues.some((msg) => msg.includes("不在当前视频可选帧率范围内"))).toBe(true);
        expect(fpsIssues.some((msg) => msg.includes("仅支持 le30/le60/le120"))).toBe(true);
        expect(fpsIssues.some((msg) => msg.includes("videoGenerateAudio 仅支持 true/false"))).toBe(true);

        const fixedCap = {
            video: {
                operations: ["text_to_video"],
                resolutions: ["768p横", "768p竖"],
                fixedScreenSpec: { resolutions: ["768p横", "768p竖"], defaultResolution: "768p横" },
            },
        };
        expect(
            priceSelectorIssueMessages({
                capability: "video",
                capabilityConfig: fixedCap,
                tiers: [tierWithSelector({ vquality: "768p横" })],
            }),
        ).toEqual([]);

        const fixedSizeIssues = priceSelectorIssueMessages({
            capability: "video",
            capabilityConfig: fixedCap,
            tiers: [tierWithSelector({ vquality: "768p横", size: "16:9" })],
        });
        expect(fixedSizeIssues.some((msg) => msg.includes("固定画面规格模型不应配置画幅条件"))).toBe(true);
    });
});
