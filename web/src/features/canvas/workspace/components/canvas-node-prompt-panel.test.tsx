// @vitest-environment jsdom
import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasNodePromptPanel } from "./canvas-node-prompt-panel";

vi.mock("@/shared/hooks/use-billing-quote", () => ({
    useBillingQuote: () => ({ credits: 10, amountMicrocredits: 10_000_000, estimated: false, tone: "quote", loading: false, error: "" }),
    billingQuoteLabel: () => "预计 10",
    billingQuoteCompactAmount: () => "10",
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key?: string, fallback?: string) => fallback || "",
}));

vi.mock("@/shared/api/resource-access", () => ({
    resolveResourceDisplayUrl: async (_key?: string, fallback?: string) => fallback || "",
}));

vi.mock("@/shared/components/workbench/model-picker", () => ({
    ModelPicker: (props: Record<string, unknown>) => (
        <div data-testid="mock-model-picker" data-draft={String(Boolean(props.videoDraftMode))} />
    ),
}));

vi.mock("./canvas-video-settings-popover", async (importOriginal) => {
    const actual = await importOriginal<typeof import("./canvas-video-settings-popover")>();
    return {
        ...actual,
        CanvasVideoSettingsPopover: () => <div data-testid="mock-video-settings" />,
        FrameReferencePicker: ({ label }: { label: string }) => <div>{label}</div>,
        FrameReferenceTile: ({ label }: { label: string }) => <div>{label}</div>,
    };
});

vi.mock("./canvas-prompt-library", () => ({
    CanvasPromptLibrary: () => <div />,
}));

afterEach(cleanup);

function makeVideoNode(metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return {
        id: "video-node-1",
        type: CanvasNodeType.Video,
        title: "视频节点",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata,
    };
}

const IMAGE_1: CanvasNodeData = {
    id: "img-1",
    type: CanvasNodeType.Image,
    title: "首帧图",
    position: { x: 0, y: 0 },
    width: 100,
    height: 100,
    metadata: { content: "https://example.com/1.png", storageKey: "resource:img-1" },
};

const IMAGE_2: CanvasNodeData = {
    id: "img-2",
    type: CanvasNodeType.Image,
    title: "参考图2",
    position: { x: 0, y: 0 },
    width: 100,
    height: 100,
    metadata: { content: "https://example.com/2.png", storageKey: "resource:img-2" },
};

const TEXT_1: CanvasNodeData = {
    id: "txt-1",
    type: CanvasNodeType.Text,
    title: "脚本",
    position: { x: 0, y: 0 },
    width: 100,
    height: 100,
    metadata: { content: "航拍城市夜景" },
};

const MENTIONS: CanvasResourceReference[] = [
    {
        id: "图片1",
        nodeId: "img-1",
        kind: "image",
        label: "图片1",
        title: "首帧图",
        previewUrl: "https://example.com/1.png",
        storageKey: "resource:img-1",
        active: true,
    },
    {
        id: "图片2",
        nodeId: "img-2",
        kind: "image",
        label: "图片2",
        title: "参考图2",
        previewUrl: "https://example.com/2.png",
        storageKey: "resource:img-2",
        active: true,
    },
    {
        id: "txt-1",
        nodeId: "txt-1",
        kind: "text",
        label: "文本1",
        title: "脚本",
        text: "航拍城市夜景",
        active: true,
    },
];

describe("CanvasNodePromptPanel 视频 @ 媒体引用拦截", () => {
    test("文生模式下输入统一格式 @图片1 实时拦截并提示，输入 @文本1 不误拦", () => {
        const node = makeVideoNode({
            videoReferenceMode: "text",
            prompt: "参考 @图片1 生成一段奔跑视频",
        });
        const { rerender } = render(
            <CanvasNodePromptPanel
                node={node}
                mentionReferences={MENTIONS}
                connectedNodes={[IMAGE_1, IMAGE_2, TEXT_1]}
                onPromptChange={vi.fn()}
                onConfigChange={vi.fn()}
                onGenerate={vi.fn()}
                onStop={vi.fn()}
            />,
        );

        const alert = screen.getByRole("alert");
        expect(alert.textContent).toContain("文生视频不使用媒体引用");
        const submitButton = screen.getByRole("button", { name: "生成" });
        expect(submitButton).toBeDisabled();
        expect(submitButton.getAttribute("title")).toContain("文生视频不使用媒体引用");

        // 仅引用文本节点时不应被媒体拦截
        rerender(
            <CanvasNodePromptPanel
                node={makeVideoNode({ videoReferenceMode: "text", prompt: "根据 @文本1 生成视频" })}
                mentionReferences={MENTIONS}
                connectedNodes={[IMAGE_1, IMAGE_2, TEXT_1]}
                onPromptChange={vi.fn()}
                onConfigChange={vi.fn()}
                onGenerate={vi.fn()}
                onStop={vi.fn()}
            />,
        );
        expect(screen.queryByRole("alert")).toBeNull();
        expect(screen.getByRole("button", { name: "生成" })).not.toBeDisabled();
    });

    test("首尾帧模式下引用非首尾帧的 @图片2 实时拦截，引用首帧 @图片1 允许提交", () => {
        const baseMeta: CanvasNodeData["metadata"] = {
            videoReferenceMode: "frames",
            firstFrameNodeId: "img-1",
        };
        const { rerender } = render(
            <CanvasNodePromptPanel
                node={makeVideoNode({ ...baseMeta, prompt: "融合 @图片2 的风格" })}
                mentionReferences={MENTIONS}
                connectedNodes={[IMAGE_1, IMAGE_2, TEXT_1]}
                videoFrameOptions={[
                    { nodeId: "img-1", label: "首帧图" },
                    { nodeId: "img-2", label: "参考图2" },
                ]}
                onPromptChange={vi.fn()}
                onConfigChange={vi.fn()}
                onGenerate={vi.fn()}
                onStop={vi.fn()}
            />,
        );

        const alert = screen.getByRole("alert");
        expect(alert.textContent).toContain("首尾帧以外的素材");
        expect(screen.getByRole("button", { name: "生成" })).toBeDisabled();

        rerender(
            <CanvasNodePromptPanel
                node={makeVideoNode({ ...baseMeta, prompt: "围绕 @图片1 缓慢推镜" })}
                mentionReferences={MENTIONS}
                connectedNodes={[IMAGE_1, IMAGE_2, TEXT_1]}
                videoFrameOptions={[
                    { nodeId: "img-1", label: "首帧图" },
                    { nodeId: "img-2", label: "参考图2" },
                ]}
                onPromptChange={vi.fn()}
                onConfigChange={vi.fn()}
                onGenerate={vi.fn()}
                onStop={vi.fn()}
            />,
        );
        expect(screen.queryByRole("alert")).toBeNull();
        expect(screen.getByRole("button", { name: "生成" })).not.toBeDisabled();
    });

    test("样片节点展开「继续生成样片」后切换视频模型导致 defaultDraftResolution 变化时，不会强制收起回成片卡", () => {
        const previousConfig = useConfigStore.getState().config;
        const previousPublicSettings = useConfigStore.getState().publicSettings;
        const catalog: AiConfig = {
            ...defaultConfig,
            model: "sd-a",
            videoModel: "sd-a",
            videoChannelId: "ch-1",
            activeChannelId: "ch-1",
            publicChannels: [
                {
                    id: "ch-1",
                    name: "视频渠道",
                    models: ["sd-a", "sd-b"],
                    modelCosts: [
                        {
                            model: "sd-a",
                            capability: "video",
                            capabilityConfig: {
                                video: {
                                    operations: ["text_to_video"],
                                    resolutions: ["480p", "720p"],
                                    ratios: ["16:9"],
                                    duration: { values: [5] },
                                    draft: { resolution: "480p", finalResolutions: ["720p"] },
                                },
                            },
                        },
                        {
                            model: "sd-b",
                            capability: "video",
                            capabilityConfig: {
                                video: {
                                    operations: ["text_to_video"],
                                    resolutions: ["480p", "1080p", "4k"],
                                    ratios: ["16:9"],
                                    duration: { values: [5] },
                                    draft: { resolution: "480p", finalResolutions: ["1080p", "4k"] },
                                },
                            },
                        },
                    ],
                },
            ],
        };
        useConfigStore.setState({
            config: catalog,
            publicSettings: { modelChannel: { channels: catalog.publicChannels } } as never,
        });
        try {
            const draftNodeA = makeVideoNode({
                model: "sd-a",
                channelId: "ch-1",
                status: "success",
                content: "https://cdn.example/draft.mp4",
                videoDraft: true,
                videoDraftStage: "draft_ready",
                videoDraftSourceTaskId: "task-draft-1",
                prompt: "测试样片",
            });
            const { rerender } = render(
                <CanvasNodePromptPanel
                    node={draftNodeA}
                    onPromptChange={vi.fn()}
                    onConfigChange={vi.fn()}
                    onGenerate={vi.fn()}
                    onStop={vi.fn()}
                />,
            );

            // 初始默认在「生成成片」精简卡片，不含提示词输入框
            expect(screen.queryByRole("button", { name: "生成" })).toBeNull();

            // 点击「继续生成样片」展开下方输入框
            fireEvent.click(screen.getByRole("button", { name: "继续生成样片" }));
            expect(screen.getByRole("button", { name: "生成" })).toBeInTheDocument();

            // 切换视频模型到 sd-b（defaultDraftResolution 由 720p 变为 1080p），绝不能强制切回「生成成片」收起输入框
            rerender(
                <CanvasNodePromptPanel
                    node={{
                        ...draftNodeA,
                        metadata: { ...draftNodeA.metadata, model: "sd-b" },
                    }}
                    onPromptChange={vi.fn()}
                    onConfigChange={vi.fn()}
                    onGenerate={vi.fn()}
                    onStop={vi.fn()}
                />,
            );
            expect(screen.getByRole("button", { name: "生成" })).toBeInTheDocument();
        } finally {
            useConfigStore.setState({ config: previousConfig, publicSettings: previousPublicSettings });
        }
    });

    test("全局 videoMode 为 draft 时，节点显式 videoDraft=false 面板样片开关与仅参考提交均保持关闭", () => {
        const previousConfig = useConfigStore.getState().config;
        const previousPublicSettings = useConfigStore.getState().publicSettings;
        const catalog: AiConfig = {
            ...defaultConfig,
            model: "sd-ref",
            videoModel: "sd-ref",
            videoChannelId: "ch-1",
            activeChannelId: "ch-1",
            videoMode: "draft",
            publicChannels: [
                {
                    id: "ch-1",
                    name: "视频渠道",
                    models: ["sd-ref"],
                    modelCosts: [
                        {
                            model: "sd-ref",
                            capability: "video",
                            capabilityConfig: {
                                video: {
                                    operations: ["text_to_video", "image_to_video", "reference_to_video"],
                                    defaultOperation: "reference_to_video",
                                    resolutions: ["480p", "720p"],
                                    ratios: ["16:9"],
                                    duration: { values: [5] },
                                    references: { maxImages: 4, maxVideos: 1, maxAudios: 1 },
                                    draft: { resolution: "480p", finalResolutions: ["720p"], referenceOnly: true },
                                },
                            },
                        },
                    ],
                },
            ],
        };
        useConfigStore.setState({
            config: catalog,
            publicSettings: { modelChannel: { channels: catalog.publicChannels } } as never,
        });
        try {
            render(
                <CanvasNodePromptPanel
                    node={makeVideoNode({ model: "sd-ref", channelId: "ch-1", videoDraft: false, prompt: "" })}
                    mentionReferences={MENTIONS}
                    connectedNodes={[IMAGE_1]}
                    onPromptChange={vi.fn()}
                    onConfigChange={vi.fn()}
                    onGenerate={vi.fn()}
                    onStop={vi.fn()}
                />,
            );
            expect(screen.getByTestId("mock-model-picker")).toHaveAttribute("data-draft", "false");
            // 因样片关闭，空提示词不应被 referenceOnly 样片放行
            expect(screen.getByRole("button", { name: "生成" })).toBeDisabled();
        } finally {
            useConfigStore.setState({ config: previousConfig, publicSettings: previousPublicSettings });
        }
    });

    test("人像质感派生节点展示内嵌人像质感浮层、修改档位同步配置，且留空文字即可直接提交生成", () => {
        const onConfigChange = vi.fn();
        const onGenerate = vi.fn();
        const portraitNode: CanvasNodeData = {
            id: "img-portrait-1",
            type: CanvasNodeType.Image,
            title: "人物 · 人像质感",
            position: { x: 0, y: 0 },
            width: 320,
            height: 320,
            metadata: {
                workflowKind: "portrait-texture",
                prompt: "",
                portraitTexture: {
                    personSceneFusion: "deep",
                    lightingFusion: "natural",
                    skin: "natural",
                    texture: "natural",
                    sharpness: "standard",
                },
            },
        };
        render(
            <CanvasNodePromptPanel
                node={portraitNode}
                connectedNodes={[IMAGE_1]}
                onPromptChange={vi.fn()}
                onConfigChange={onConfigChange}
                onGenerate={onGenerate}
                onStop={vi.fn()}
            />,
        );
        const popoverTrigger = screen.getByRole("button", { name: "展开人像质感参数面板" });
        expect(popoverTrigger).toBeTruthy();
        fireEvent.click(popoverTrigger);
        const highSharpness = screen.getByRole("radio", { name: "高清锐化" });
        fireEvent.click(highSharpness);
        expect(onConfigChange).toHaveBeenCalledWith(
            "img-portrait-1",
            expect.objectContaining({
                portraitTexture: expect.objectContaining({ sharpness: "high" }),
            }),
        );
        const generateBtn = screen.getByRole("button", { name: "生成" });
        expect(generateBtn).not.toBeDisabled();
        fireEvent.click(generateBtn);
        expect(onGenerate).toHaveBeenCalledWith("img-portrait-1", "image", "");
    });

    test("放大编辑弹窗具备完整底栏可直接提交生成，并支持参考卡片点击插 @引用、一键引用全文与文本多份数", () => {
        const onPromptChange = vi.fn();
        const onConfigChange = vi.fn();
        const onGenerate = vi.fn();
        const imageNode: CanvasNodeData = {
            id: "img-expand-1",
            type: CanvasNodeType.Image,
            title: "海报",
            position: { x: 0, y: 0 },
            width: 320,
            height: 320,
            metadata: { prompt: "参考图1生成海报" },
        };
        const { rerender } = render(
            <CanvasNodePromptPanel
                node={imageNode}
                connectedNodes={[IMAGE_1]}
                mentionReferences={[
                    { id: "ref-1", nodeId: IMAGE_1.id, kind: "image", label: "图片1", title: IMAGE_1.title, active: true },
                ]}
                onPromptChange={onPromptChange}
                onConfigChange={onConfigChange}
                onGenerate={onGenerate}
                onStop={vi.fn()}
            />,
        );

        // 点击底栏「智能引用」->「一键引用全文」将 图1 转为 @图片1
        fireEvent.click(screen.getByRole("button", { name: "智能引用" }));
        fireEvent.click(screen.getByRole("button", { name: "一键引用全文" }));
        expect(onPromptChange).toHaveBeenCalledWith("img-expand-1", "参考@图片1 生成海报");

        // 点击放大编辑弹窗，弹窗内直接包含发送生成按钮
        fireEvent.click(screen.getByRole("button", { name: "放大编辑" }));
        const generateButtons = screen.getAllByRole("button", { name: "生成" });
        expect(generateButtons.length).toBeGreaterThanOrEqual(2);
        fireEvent.click(generateButtons[generateButtons.length - 1]!);
        expect(onGenerate).toHaveBeenCalledWith("img-expand-1", "image", "参考@图片1 生成海报");

        // 文本节点展示多份数控制（1~15 份）
        const textNode: CanvasNodeData = {
            id: "txt-multi-1",
            type: CanvasNodeType.Text,
            title: "文案草稿",
            position: { x: 0, y: 0 },
            width: 280,
            height: 160,
            metadata: { prompt: "写 3 条广告语", count: 3 },
        };
        rerender(
            <CanvasNodePromptPanel
                node={textNode}
                onPromptChange={onPromptChange}
                onConfigChange={onConfigChange}
                onGenerate={onGenerate}
                onStop={vi.fn()}
            />,
        );
        const countInput = screen.getByLabelText("文本生成份数") as HTMLInputElement;
        expect(countInput.value).toBe("3");
    });

    test("视频首尾帧模式点击「互换首尾帧」原子交换 firstFrameNodeId 与 lastFrameNodeId", () => {
        const previousConfig = useConfigStore.getState().config;
        const previousPublicSettings = useConfigStore.getState().publicSettings;
        const catalog: AiConfig = {
            ...defaultConfig,
            model: "vid-frames",
            videoModel: "vid-frames",
            videoChannelId: "ch-frames",
            activeChannelId: "ch-frames",
            publicChannels: [
                {
                    id: "ch-frames",
                    name: "首尾帧视频渠道",
                    models: ["vid-frames"],
                    modelCosts: [
                        {
                            model: "vid-frames",
                            capability: "video",
                            capabilityConfig: {
                                video: {
                                    operations: ["image_to_video", "text_to_video"],
                                    resolutions: ["720p"],
                                    ratios: ["16:9"],
                                    duration: { values: [5] },
                                    input: { maxImages: 2 },
                                    modeLimits: {
                                        image_to_video: { maxImages: 2, inputRoles: ["first_frame", "last_frame"] },
                                    },
                                },
                            },
                        },
                    ],
                },
            ],
        };
        useConfigStore.setState({
            config: catalog,
            publicSettings: { modelChannel: { channels: catalog.publicChannels } } as never,
        });
        try {
            const onConfigChange = vi.fn();
            const videoNode = makeVideoNode({
                model: "vid-frames",
                channelId: "ch-frames",
                videoReferenceMode: "frames",
                firstFrameNodeId: IMAGE_1.id,
                lastFrameNodeId: IMAGE_2.id,
                prompt: "镜头缓慢推进",
            });
            render(
                <CanvasNodePromptPanel
                    node={videoNode}
                    connectedNodes={[IMAGE_1, IMAGE_2]}
                    videoFrameOptions={[
                        { nodeId: IMAGE_1.id, label: "图 1", previewUrl: IMAGE_1.metadata?.content },
                        { nodeId: IMAGE_2.id, label: "图 2", previewUrl: IMAGE_2.metadata?.content },
                    ]}
                    onPromptChange={vi.fn()}
                    onConfigChange={onConfigChange}
                    onGenerate={vi.fn()}
                    onStop={vi.fn()}
                />,
            );

            fireEvent.click(screen.getByRole("button", { name: "互换首尾帧" }));
            expect(onConfigChange).toHaveBeenCalledWith(
                videoNode.id,
                expect.objectContaining({
                    firstFrameNodeId: IMAGE_2.id,
                    lastFrameNodeId: IMAGE_1.id,
                }),
            );
        } finally {
            useConfigStore.setState({ config: previousConfig, publicSettings: previousPublicSettings });
        }
    });
});
