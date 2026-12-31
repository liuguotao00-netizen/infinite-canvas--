import { fireEvent, render, screen } from "@testing-library/react";
import { ConfigProvider, Form } from "antd";
import { useState } from "react";
import { beforeEach, describe, expect, test } from "vitest";

import { CapabilityEffectPreviewModal } from "./capability-effect-preview-modal";
import { CapabilityParametersSection } from "./capability-parameters-section";
import type { CapabilityConfigRecord } from "./capability-config-utils";

function renderParametersSection(initialConfig: CapabilityConfigRecord, withPreview = false) {
    let latestConfig: CapabilityConfigRecord = initialConfig;

    function Harness() {
        const [config, setConfig] = useState<CapabilityConfigRecord>(initialConfig);
        latestConfig = config;
        return (
            <ConfigProvider>
                <Form layout="vertical">
                    <CapabilityParametersSection
                        capability="video"
                        protocol="volcengine-ark-video"
                        modelKey="doubao-seedance-2-5"
                        valueText={JSON.stringify(config, null, 2)}
                        config={config}
                        patch={(mutator) => {
                            setConfig((prev) => {
                                const cloned = structuredClone(prev);
                                mutator(cloned);
                                latestConfig = cloned;
                                return cloned;
                            });
                        }}
                        onChangeText={(next) => {
                            const parsed = JSON.parse(next) as CapabilityConfigRecord;
                            setConfig(parsed);
                            latestConfig = parsed;
                        }}
                        videoPresetFor={() => undefined}
                    />
                    {withPreview ? (
                        <CapabilityEffectPreviewModal
                            open
                            onClose={() => undefined}
                            capability="video"
                            protocol="volcengine-ark-video"
                            modelKey="doubao-seedance-2-5"
                            config={config}
                        />
                    ) : null}
                </Form>
            </ConfigProvider>
        );
    }

    const view = render(<Harness />);
    return { ...view, getConfig: () => latestConfig };
}

describe("CapabilityParametersSection 视频样片、预览区与 depth 处理契约对齐", () => {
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

    test("样片文案统一、展示 referenceOnly，并在右侧预览区展示 draft 与 processing，maxSourceSeconds 为空时不伪造 180", () => {
        renderParametersSection({
            version: 1,
            video: {
                operations: ["enhance"],
                defaultOperation: "enhance",
                resolutions: ["1080p", "4k"],
                defaultResolution: "1080p",
                ratios: ["16:9"],
                defaultRatio: "16:9",
                duration: { selection: "enum", values: [5], default: 5 },
                draft: { resolution: "480p", finalResolutions: ["720p", "1080p"], referenceOnly: true },
                processing: { fpsPolicy: "user_select", fpsOptions: [24, 30, 60] },
            },
        }, true);

        expect(screen.queryByText("草稿成片")).toBeNull();
        expect(screen.getAllByText("样片").length).toBeGreaterThanOrEqual(2);
        expect(screen.getByText("支持仅参考素材生样片")).toBeTruthy();
        expect(screen.getByText("仅参考素材生样片")).toBeTruthy();
        expect(screen.getByText("预览 480p")).toBeTruthy();
        expect(screen.getByText("成片 720p / 1080p")).toBeTruthy();
        expect(screen.getByText("视频处理")).toBeTruthy();
        expect(screen.getByText("24fps")).toBeTruthy();
        expect(screen.getByText("60fps")).toBeTruthy();

        // maxSourceSeconds 未配置时保持留空，不硬编码回显 180
        const maxSourceInput = screen.getByPlaceholderText(/源时长上限/) as HTMLInputElement;
        expect(maxSourceInput.value).toBe("");
    });

    test("操作集合切为仅 depth（取消 enhance）时自动将 fpsPolicy 收敛为 keep_source 并清理 fpsOptions", () => {
        const { getConfig } = renderParametersSection({
            version: 1,
            video: {
                operations: ["enhance", "depth"],
                defaultOperation: "enhance",
                resolutions: ["1080p"],
                defaultResolution: "1080p",
                ratios: [],
                defaultRatio: "",
                duration: { selection: "enum", values: [5], default: 5 },
                processing: { fpsPolicy: "user_select", fpsOptions: [24, 30, 60], maxSourceSeconds: 120 },
            },
        });

        const enhanceCheckbox = screen.getByRole("checkbox", { name: "画质增强" });
        fireEvent.click(enhanceCheckbox);

        const video = getConfig().video as Record<string, unknown>;
        const processing = video.processing as Record<string, unknown>;
        expect(video.operations).toEqual(["depth"]);
        expect(processing.fpsPolicy).toBe("keep_source");
        expect(processing.fpsOptions).toBeUndefined();
    });
});
