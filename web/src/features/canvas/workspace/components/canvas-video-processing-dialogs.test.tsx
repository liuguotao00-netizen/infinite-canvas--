// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { App } from "antd";
import { beforeEach, describe, expect, test, vi } from "vitest";

const quoteState = vi.hoisted(() => ({
    credits: 15 as number | null,
    amountMicrocredits: 15_000_000 as number | null,
    estimated: true,
    tone: "quote" as "quote" | "local" | "usage" | "loading" | "unavailable",
    loading: false,
    error: "",
}));

vi.mock("@/shared/hooks/use-billing-quote", () => ({
    useBillingQuote: () => quoteState,
    billingQuoteLabel: (s: { credits: number | null; estimated: boolean; tone: string }) => {
        if (s.credits !== null) return `${s.estimated ? "预估" : "预计"} ${s.credits}`;
        if (s.tone === "loading") return "正在计算";
        return "报价暂不可用";
    },
}));

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { CanvasVideoEnhanceDialog } from "./canvas-video-enhance-dialog";
import { CanvasVideoDepthDialog } from "./canvas-video-depth-dialog";
import { CanvasVideoSegmentDialog } from "./canvas-video-segment-dialog";
import { CanvasVideoFrameDialog } from "./canvas-video-frame-dialog";

const videoNode: CanvasNodeData = {
    id: "vid-1",
    type: CanvasNodeType.Video,
    title: "测试视频",
    position: { x: 0, y: 0 },
    width: 320,
    height: 180,
    metadata: {
        storageKey: "resource:vid-1",
        naturalWidth: 1920,
        naturalHeight: 1080,
        durationMs: 6000,
        status: "success",
    },
};

const processingConfig: AiConfig = {
    ...defaultConfig,
    models: ["enh-raw-v1", "enh-raw-v2", "depth-raw-v1", "ref-video-v1"],
    publicChannels: [
        {
            id: "ch-1",
            name: "测试渠道",
            enabled: true,
            models: ["enh-raw-v1", "enh-raw-v2", "depth-raw-v1", "ref-video-v1"],
            modelCosts: [
                {
                    model: "enh-raw-v1",
                    displayName: "超清增强 Pro",
                    capability: "video",
                    capabilityConfig: {
                        video: {
                            defaultOperation: "enhance",
                            operations: ["enhance"],
                            resolutions: ["720p", "1080p", "2k"],
                            defaultResolution: "2k",
                            processing: { maxSourceSeconds: 30, fpsPolicy: "keep_source", fpsOptions: [] },
                        },
                    },
                },
                {
                    model: "enh-raw-v2",
                    displayName: "极速增强 Lite",
                    capability: "video",
                    capabilityConfig: {
                        video: {
                            defaultOperation: "enhance",
                            operations: ["enhance"],
                            resolutions: ["1080p", "2k"],
                            defaultResolution: "2k",
                            processing: { maxSourceSeconds: 30, fpsPolicy: "keep_source", fpsOptions: [] },
                        },
                    },
                },
                {
                    model: "depth-raw-v1",
                    displayName: "深度估算 HD",
                    capability: "video",
                    capabilityConfig: {
                        video: {
                            defaultOperation: "depth",
                            operations: ["depth"],
                            processing: { maxSourceSeconds: 60 },
                        },
                    },
                },
                {
                    model: "ref-video-v1",
                    displayName: "参考生成 Pro",
                    capability: "video",
                    capabilityConfig: {
                        video: {
                            defaultOperation: "reference_to_video",
                            operations: ["reference_to_video"],
                            references: { maxVideos: 1 },
                        },
                    },
                },
            ],
        },
    ],
};

describe("视频增强与相对深度弹窗报价、可读模型名与防盲扣验证", () => {
    beforeEach(() => {
        useConfigStore.setState({ publicSettings: null });
        quoteState.credits = 15;
        quoteState.amountMicrocredits = 15_000_000;
        quoteState.estimated = true;
        quoteState.tone = "quote";
        quoteState.loading = false;
        quoteState.error = "";
    });

    test("CanvasVideoEnhanceDialog 展示实时积分报价、友好模型名且默认折叠精确码率", () => {
        render(
            <App>
                <CanvasVideoEnhanceDialog
                    node={videoNode}
                    open
                    config={processingConfig}
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </App>,
        );

        expect(screen.getByText(/预估 15 积分/)).toBeInTheDocument();
        expect(screen.getByText("超清增强 Pro")).toBeInTheDocument();
        expect(screen.queryByLabelText("精确码率（kbps）")).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /高级参数/ }));
        expect(screen.getByLabelText("精确码率（kbps）")).toBeInTheDocument();
    });

    test("CanvasVideoDepthDialog 报价报错时禁用开始处理按钮防止盲目扣费", () => {
        quoteState.credits = null;
        quoteState.tone = "unavailable";
        quoteState.error = "当前未配置深度模型单价";

        render(
            <App>
                <CanvasVideoDepthDialog
                    node={videoNode}
                    open
                    config={processingConfig}
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </App>,
        );

        expect(screen.getByText("当前未配置深度模型单价")).toBeInTheDocument();
        expect(screen.getByText(/建议分辨率不超过 2K/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "开始处理" })).toBeDisabled();
    });

    test("CanvasVideoDepthDialog 与 CanvasVideoEnhanceDialog 在 quote.tone === unavailable 且无 error 时均展示清晰提示而非静默禁按钮", () => {
        quoteState.credits = null;
        quoteState.tone = "unavailable";
        quoteState.loading = false;
        quoteState.error = "";

        const { unmount } = render(
            <App>
                <CanvasVideoDepthDialog
                    node={videoNode}
                    open
                    config={processingConfig}
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </App>,
        );
        expect(screen.getByText(/暂未获取到有效积分报价/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "开始处理" })).toBeDisabled();
        unmount();

        render(
            <App>
                <CanvasVideoEnhanceDialog
                    node={videoNode}
                    open
                    config={processingConfig}
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </App>,
        );
        expect(screen.getByText(/暂未获取到有效积分报价/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "开始增强" })).toBeDisabled();
    });

    test("全局关闭积分功能时隐藏报价且允许相对深度弹窗正常提交", () => {
        useConfigStore.setState({
            publicSettings: {
                features: { creditsEnabled: false, frontendModelsEnabled: false },
            } as unknown as ReturnType<typeof useConfigStore.getState>["publicSettings"],
        });
        quoteState.credits = null;
        quoteState.tone = "unavailable";
        quoteState.error = "未配置单价";

        render(
            <App>
                <CanvasVideoDepthDialog
                    node={videoNode}
                    open
                    config={processingConfig}
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </App>,
        );

        expect(screen.queryByText("未配置单价")).not.toBeInTheDocument();
        expect(screen.getByRole("button", { name: "开始处理" })).not.toBeDisabled();
    });

    test("CanvasVideoSegmentDialog 展示可读模型名并通过 submittedRef 阻止连点重复提交", () => {
        const onConfirm = vi.fn();
        const segmentConfig: AiConfig = {
            ...processingConfig,
            models: [...processingConfig.models, "ref-video-v1"],
            videoModel: "ref-video-v1",
        };
        const directVideoNode: CanvasNodeData = {
            ...videoNode,
            metadata: { ...videoNode.metadata, storageKey: undefined, content: "https://cdn.example/clip.mp4" },
        };
        render(
            <App>
                <CanvasVideoSegmentDialog
                    node={directVideoNode}
                    open
                    config={segmentConfig}
                    onClose={() => undefined}
                    onConfirm={onConfirm}
                />
            </App>,
        );

        expect(screen.getByText("参考生成 Pro")).toBeInTheDocument();
        const submitBtn = screen.getByRole("button", { name: "创建参考与生成节点" });
        fireEvent.click(submitBtn);
        fireEvent.click(submitBtn);
        expect(onConfirm).toHaveBeenCalledTimes(1);
    });

    test("CanvasVideoFrameDialog 重复添加同一时间点弹出清晰提示不静默吞掉", async () => {
        const directVideoNode: CanvasNodeData = {
            ...videoNode,
            metadata: { ...videoNode.metadata, storageKey: undefined, content: "https://cdn.example/clip.mp4" },
        };
        render(
            <App>
                <CanvasVideoFrameDialog
                    node={directVideoNode}
                    open
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </App>,
        );

        const firstFrameBtn = screen.getByRole("button", { name: "首帧" });
        fireEvent.click(firstFrameBtn);
        fireEvent.click(firstFrameBtn);
        expect(await screen.findByText("该时间点画面已在提取列表中")).toBeInTheDocument();
    });
});
