import { act, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { App } from "antd";
import type { ReactNode } from "react";
import { describe, expect, test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import type { ReferenceImage } from "@/shared/types/image";

vi.mock("@/shared/hooks/use-billing-quote", () => ({
    useBillingQuote: () => ({ credits: 10, amountMicrocredits: 10_000_000, estimated: false, tone: "quote", loading: false, error: "" }),
    billingQuoteLabel: () => "预计 10",
    billingQuoteCompactAmount: () => "10",
}));

vi.mock("@/shared/components/workbench/model-picker", () => ({
    ModelPicker: ({ className }: { className?: string }) => <div data-testid="mock-model-picker" className={className} />,
}));

import { useVideoPageState } from "./use-video-page-state";
import { WorkbenchPanel } from "./video-composer";

function buildVideoConfig(videoMode: string): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-pro",
        videoModel: "seedance-pro",
        videoChannelId: "ch-video",
        activeChannelId: "ch-video",
        videoMode,
        publicChannels: [
            {
                id: "ch-video",
                name: "视频渠道",
                models: ["seedance-pro"],
                modelCosts: [
                    {
                        model: "seedance-pro",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                defaultOperation: "image_to_video",
                                resolutions: ["720p"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                references: { maxImages: 2, maxVideos: 0, maxAudios: 0 },
                                modeLimits: {
                                    text_to_video: { inputRoles: ["prompt"], maxImages: 0 },
                                    image_to_video: { inputRoles: ["prompt", "first_frame", "last_frame"], maxImages: 2 },
                                },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

const firstFrame: ReferenceImage = {
    id: "frame-first",
    name: "opening-shot.png",
    type: "image/png",
    dataUrl: "data:image/png;base64,AAA",
    storageKey: "resource:first-frame",
};

const lastFrame: ReferenceImage = {
    id: "frame-last",
    name: "ending-shot.png",
    type: "image/png",
    dataUrl: "data:image/png;base64,BBB",
    storageKey: "resource:last-frame",
};

describe("WorkbenchPanel（视频工作台输入校验与未使用首尾帧清理）", () => {
    test("切换至不支持首尾帧的模式时，未使用首尾帧提供独立删除按钮并触发 onRemoveFrame", () => {
        const onRemoveFrame = vi.fn();
        render(
            <App>
                <WorkbenchPanel
                    prompt="城市航拍"
                    references={[]}
                    firstFrame={firstFrame}
                    lastFrame={lastFrame}
                    videoReferences={[]}
                    audioReferences={[]}
                    config={buildVideoConfig("text_to_video")}
                    model="seedance-pro"
                    canGenerate={true}
                    running={false}
                    pendingCount={0}
                    taskCount={1}
                    onTaskCountChange={() => undefined}
                    updateConfig={() => undefined}
                    openConfigDialog={() => undefined}
                    onPromptChange={() => undefined}
                    onOpenPromptLibrary={() => undefined}
                    onOpenAssetPicker={() => undefined}
                    onOperationChange={() => undefined}
                    onUploadReferences={() => undefined}
                    onUploadFrame={() => undefined}
                    onRemoveFrame={onRemoveFrame}
                    onRemoveReference={() => undefined}
                    onMoveReference={() => undefined}
                    onRemoveVideoReference={() => undefined}
                    onMoveVideoReference={() => undefined}
                    onRemoveAudioReference={() => undefined}
                    onMoveAudioReference={() => undefined}
                    onGenerate={() => undefined}
                />
            </App>,
        );

        expect(screen.getByText("opening-shot.png")).toBeInTheDocument();
        expect(screen.getByText("ending-shot.png")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: "移除未使用首帧" }));
        expect(onRemoveFrame).toHaveBeenCalledWith("first");

        fireEvent.click(screen.getByRole("button", { name: "移除未使用尾帧" }));
        expect(onRemoveFrame).toHaveBeenCalledWith("last");
    });

    test("存在 validationErrors（首尾帧重复）时，即使 canGenerate=true 也严格禁用提交按钮", () => {
        const duplicateLastFrame: ReferenceImage = {
            ...lastFrame,
            id: "frame-last-dup",
            storageKey: firstFrame.storageKey,
        };
        const { rerender } = render(
            <App>
                <WorkbenchPanel
                    prompt="镜头推进"
                    references={[]}
                    firstFrame={firstFrame}
                    lastFrame={duplicateLastFrame}
                    videoReferences={[]}
                    audioReferences={[]}
                    config={buildVideoConfig("image_to_video")}
                    model="seedance-pro"
                    canGenerate={true}
                    running={false}
                    pendingCount={0}
                    taskCount={1}
                    onTaskCountChange={() => undefined}
                    updateConfig={() => undefined}
                    openConfigDialog={() => undefined}
                    onPromptChange={() => undefined}
                    onOpenPromptLibrary={() => undefined}
                    onOpenAssetPicker={() => undefined}
                    onOperationChange={() => undefined}
                    onUploadReferences={() => undefined}
                    onUploadFrame={() => undefined}
                    onRemoveFrame={() => undefined}
                    onRemoveReference={() => undefined}
                    onMoveReference={() => undefined}
                    onRemoveVideoReference={() => undefined}
                    onMoveVideoReference={() => undefined}
                    onRemoveAudioReference={() => undefined}
                    onMoveAudioReference={() => undefined}
                    onGenerate={() => undefined}
                />
            </App>,
        );

        expect(screen.getByText("首帧和尾帧不能使用同一张图片")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /开始生成/ })).toBeDisabled();

        // 修正为不同尾帧后，错误消失且提交按钮恢复可点击。
        rerender(
            <App>
                <WorkbenchPanel
                    prompt="镜头推进"
                    references={[]}
                    firstFrame={firstFrame}
                    lastFrame={lastFrame}
                    videoReferences={[]}
                    audioReferences={[]}
                    config={buildVideoConfig("image_to_video")}
                    model="seedance-pro"
                    canGenerate={true}
                    running={false}
                    pendingCount={0}
                    taskCount={1}
                    onTaskCountChange={() => undefined}
                    updateConfig={() => undefined}
                    openConfigDialog={() => undefined}
                    onPromptChange={() => undefined}
                    onOpenPromptLibrary={() => undefined}
                    onOpenAssetPicker={() => undefined}
                    onOperationChange={() => undefined}
                    onUploadReferences={() => undefined}
                    onUploadFrame={() => undefined}
                    onRemoveFrame={() => undefined}
                    onRemoveReference={() => undefined}
                    onMoveReference={() => undefined}
                    onRemoveVideoReference={() => undefined}
                    onMoveVideoReference={() => undefined}
                    onRemoveAudioReference={() => undefined}
                    onMoveAudioReference={() => undefined}
                    onGenerate={() => undefined}
                />
            </App>,
        );

        expect(screen.queryByText("首帧和尾帧不能使用同一张图片")).not.toBeInTheDocument();
        expect(screen.getByRole("button", { name: /开始生成/ })).toBeEnabled();
    });

    test("useVideoPageState 的 canGenerate 与 validationErrors 严格联动", () => {
        const previousConfig = useConfigStore.getState().config;
        useConfigStore.setState({ config: buildVideoConfig("image_to_video") });
        const wrapper = ({ children }: { children: ReactNode }) => <App>{children}</App>;
        try {
            const { result } = renderHook(() => useVideoPageState(), { wrapper });
            expect(result.current.canGenerate).toBe(false);

            act(() => {
                result.current.setPrompt("慢镜头推近");
            });
            expect(result.current.canGenerate).toBe(true);
            expect(result.current.validationErrors).toEqual([]);

            act(() => {
                result.current.setFirstFrame(firstFrame);
                result.current.setLastFrame({ ...lastFrame, storageKey: firstFrame.storageKey });
            });
            expect(result.current.validationErrors).toContain("首帧和尾帧不能使用同一张图片");
            expect(result.current.canGenerate).toBe(false);

            act(() => {
                result.current.setLastFrame(lastFrame);
            });
            expect(result.current.validationErrors).toEqual([]);
            expect(result.current.canGenerate).toBe(true);
        } finally {
            useConfigStore.setState({ config: previousConfig });
        }
    });

    test("样片模式且模型支持 referenceOnly 时，有参考素材放行空提示词提交；ModelPicker 移除无效 canvas-compact-control", () => {
        const previousConfig = useConfigStore.getState().config;
        const previousPublicSettings = useConfigStore.getState().publicSettings;
        const draftConfig: AiConfig = {
            ...buildVideoConfig("draft"),
            publicChannels: [
                {
                    id: "ch-video",
                    name: "Seedance 2.5",
                    models: ["seedance-pro"],
                    modelCosts: [
                        {
                            model: "seedance-pro",
                            capability: "video",
                            capabilityConfig: {
                                video: {
                                    operations: ["image_to_video", "reference_to_video"],
                                    defaultOperation: "reference_to_video",
                                    resolutions: ["480p", "720p", "1080p"],
                                    ratios: ["16:9"],
                                    duration: { values: [5] },
                                    references: { maxImages: 4, maxVideos: 1, maxAudios: 1 },
                                    draft: {
                                        resolution: "480p",
                                        finalResolutions: ["720p", "1080p"],
                                        referenceOnly: true,
                                    },
                                },
                            },
                        },
                    ],
                },
            ],
        };
        useConfigStore.setState({
            config: draftConfig,
            publicSettings: { modelChannel: { channels: draftConfig.publicChannels } } as never,
        });
        const wrapper = ({ children }: { children: ReactNode }) => <App>{children}</App>;
        try {
            const { result } = renderHook(() => useVideoPageState(), { wrapper });
            // 无参考素材且无提示词 -> 不可生成
            expect(result.current.canGenerate).toBe(false);
            // 添加参考图后，样片 referenceOnly 放行空提示词
            act(() => {
                result.current.setReferences([firstFrame]);
            });
            expect(result.current.canGenerate).toBe(true);
        } finally {
            useConfigStore.setState({ config: previousConfig, publicSettings: previousPublicSettings });
        }

        render(
            <App>
                <WorkbenchPanel
                    prompt=""
                    references={[firstFrame]}
                    firstFrame={null}
                    lastFrame={null}
                    videoReferences={[]}
                    audioReferences={[]}
                    config={draftConfig}
                    model="seedance-pro"
                    canGenerate={true}
                    running={false}
                    pendingCount={0}
                    taskCount={1}
                    onTaskCountChange={() => undefined}
                    updateConfig={() => undefined}
                    openConfigDialog={() => undefined}
                    onPromptChange={() => undefined}
                    onOpenPromptLibrary={() => undefined}
                    onOpenAssetPicker={() => undefined}
                    onOperationChange={() => undefined}
                    onUploadReferences={() => undefined}
                    onUploadFrame={() => undefined}
                    onRemoveFrame={() => undefined}
                    onRemoveReference={() => undefined}
                    onMoveReference={() => undefined}
                    onRemoveVideoReference={() => undefined}
                    onMoveVideoReference={() => undefined}
                    onRemoveAudioReference={() => undefined}
                    onMoveAudioReference={() => undefined}
                    onGenerate={() => undefined}
                />
            </App>,
        );
        expect(screen.getByTestId("mock-model-picker").className).not.toContain("canvas-compact-control");
        expect(screen.getByPlaceholderText(/直接按参考素材生成样片/)).toBeInTheDocument();
        // 开启样片模式时分辨率下拉锁定并明确提示为「480P 样片」
        const draftResolutionTrigger = screen.getByRole("combobox", { name: "样片分辨率（已锁定）：480P 样片" });
        expect(draftResolutionTrigger).toBeDisabled();
        expect(screen.getByText("480P 样片")).toBeInTheDocument();
    });
});
