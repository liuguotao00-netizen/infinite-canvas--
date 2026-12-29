import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import {
    ContractVideoSettingsPanel,
    videoResolutionLabel,
    videoResolutionOptions,
    videoSecondsLabel,
    videoSizeLabel,
} from "./contract-video-settings-panel";

function makeEnhanceConfig(fpsBand: string): AiConfig {
    return {
        ...defaultConfig,
        model: "video-enhance-pro",
        videoModel: "video-enhance-pro",
        videoChannelId: "ch-enhance",
        activeChannelId: "ch-enhance",
        videoMode: "enhance",
        vquality: "1080p",
        fpsBand,
        publicChannels: [
            {
                id: "ch-enhance",
                name: "增强渠道",
                enabled: true,
                models: ["video-enhance-pro"],
                modelCosts: [
                    {
                        model: "video-enhance-pro",
                        capability: "video",
                        billingMode: "per_second",
                        logicalPriceTiers: [
                            { id: "t-le30", selector: { operation: "enhance", fpsBand: "le30" }, billingMode: "per_second", priceCurrency: "credits", unitPriceMicrocredits: 1_000_000 },
                            { id: "t-le60", selector: { operation: "enhance", fpsBand: "le60" }, billingMode: "per_second", priceCurrency: "credits", unitPriceMicrocredits: 2_000_000 },
                        ],
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["enhance"],
                                defaultOperation: "enhance",
                                resolutions: ["1080p", "4k"],
                                defaultResolution: "1080p",
                                processing: {
                                    fpsPolicy: "user_select",
                                    fpsOptions: [24, 30, 60, 120],
                                    maxSourceSeconds: 180,
                                },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

describe("ContractVideoSettingsPanel 精确帧率选择与权威展示辅助", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({
                matches: false,
                media: query,
                onchange: null,
                addListener: () => undefined,
                removeListener: () => undefined,
                addEventListener: () => undefined,
                removeEventListener: () => undefined,
                dispatchEvent: () => false,
            }),
        });
    });

    test("fpsOptions=[24, 30, 60, 120] 下点选 24fps 仅高亮 24fps 且写出精确整数 24，价档按派生 fpsBand 校验", () => {
        const onConfigChange = vi.fn();
        const { rerender } = render(
            <ContractVideoSettingsPanel
                config={makeEnhanceConfig("")}
                operation="enhance"
                modelName="video-enhance-pro"
                onConfigChange={onConfigChange}
                theme={canvasThemes.light}
            />,
        );

        const btn24 = screen.getByRole("button", { name: "24fps" });
        const btn30 = screen.getByRole("button", { name: "30fps" });
        const btn60 = screen.getByRole("button", { name: "60fps" });
        const btn120 = screen.getByRole("button", { name: "120fps" });

        expect(btn24.hasAttribute("disabled")).toBe(false);
        expect(btn30.hasAttribute("disabled")).toBe(false);
        expect(btn60.hasAttribute("disabled")).toBe(false);
        // 价档未覆盖 le120，120fps 应按派生 fpsBand=le120 被禁用
        expect(btn120.hasAttribute("disabled")).toBe(true);

        fireEvent.click(btn24);
        expect(onConfigChange).toHaveBeenCalledWith("fpsBand", "24");

        // 回写精确 "24" 后，仅 24fps 处于选中态，30fps 绝不双高亮
        rerender(
            <ContractVideoSettingsPanel
                config={makeEnhanceConfig("24")}
                operation="enhance"
                modelName="video-enhance-pro"
                onConfigChange={onConfigChange}
                theme={canvasThemes.light}
            />,
        );
        expect(screen.getByRole("button", { name: "24fps" }).getAttribute("aria-pressed")).toBe("true");
        expect(screen.getByRole("button", { name: "30fps" }).getAttribute("aria-pressed")).toBe("false");
        expect(screen.getByRole("button", { name: "60fps" }).getAttribute("aria-pressed")).toBe("false");

        fireEvent.click(screen.getByRole("button", { name: "30fps" }));
        expect(onConfigChange).toHaveBeenLastCalledWith("fpsBand", "30");
    });

    test("导出的分辨率、画幅与时长标签辅助函数行为一致", () => {
        expect(videoResolutionOptions.map((item) => item.value)).toEqual(["480p", "720p", "1080p", "2k", "4k"]);
        expect(videoResolutionLabel("1080P")).toBe("1080p");
        expect(videoResolutionLabel("4K")).toBe("4k");
        expect(videoSizeLabel("16:9")).toBe("横屏");
        expect(videoSizeLabel("adaptive")).toBe("自适应");
        expect(videoSecondsLabel("8")).toBe("8s");
        expect(videoSecondsLabel("-1")).toBe("智能");
    });
});
