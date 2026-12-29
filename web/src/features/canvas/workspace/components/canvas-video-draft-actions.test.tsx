import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { mediaVersionFieldsBeforeReplace } from "@/features/canvas/lib/canvas-media-versions";

const effectiveConfigMock = vi.hoisted(() => ({ current: null as AiConfig | null }));

vi.mock("@/shared/stores/use-config-store", async () => {
    const actual = await vi.importActual<typeof import("@/shared/stores/use-config-store")>("@/shared/stores/use-config-store");
    return {
        ...actual,
        useEffectiveConfig: () => effectiveConfigMock.current ?? actual.useEffectiveConfig(),
    };
});

vi.mock("@/shared/hooks/use-billing-quote", () => ({
    useBillingQuote: () => ({ credits: 10, amountMicrocredits: 10_000_000, estimated: false, tone: "quote", loading: false, error: "" }),
    billingQuoteLabel: () => "预计 10",
    billingQuoteCompactAmount: () => "10",
}));

vi.mock("@/shared/components/workbench/model-picker", () => ({
    ModelPicker: () => <div data-testid="mock-model-picker" />,
}));

import {
    applyCanvasVideoTaskUpdate,
    restoreVideoDraftAfterUpgradeFailure,
} from "../canvas-generation-task-sync";
import {
    CanvasVideoDraftActions,
    isUpgradeableVideoDraftNode,
} from "./canvas-video-draft-actions";
import { CanvasNodePromptPanel } from "./canvas-node-prompt-panel";

function makeDraftConfig(finalResolutions: string[] = ["720p", "1080p", "4k"]): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ch-seedance",
        activeChannelId: "ch-seedance",
        publicChannels: [
            {
                id: "ch-seedance",
                name: "Seedance 渠道",
                models: ["seedance-2.5"],
                modelCosts: [
                    {
                        model: "seedance-2.5",
                        capability: "video",
                        protocol: "volcengine-ark",
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["text_to_video", "image_to_video", "reference_to_video"],
                                ratios: ["16:9", "9:16"],
                                defaultRatio: "16:9",
                                draft: {
                                    resolution: "480p",
                                    finalResolutions,
                                    referenceOnly: true,
                                },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

function makeDraftVideoNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "video-draft-1",
        type: CanvasNodeType.Video,
        title: "样片视频",
        position: { x: 100, y: 120 },
        width: 360,
        height: 202,
        metadata: {
            content: "https://cdn.example/draft-480p.mp4",
            storageKey: "resource:draft-480p",
            previewContent: "https://cdn.example/draft-480p.jpg",
            naturalWidth: 854,
            naturalHeight: 480,
            durationMs: 5_000,
            status: "success",
            model: "seedance-2.5",
            channelId: "ch-seedance",
            taskId: "task-draft-100",
            videoDraft: true,
            videoDraftStage: "draft_ready",
            videoDraftSourceTaskId: "task-draft-100",
            ...metadata,
        },
    };
}

describe("CanvasVideoDraftActions", () => {
    test("mode=draft 仅展示顶部双模式分段条，点击「生成成片」触发模式切换", () => {
        const config = makeDraftConfig();
        const node = makeDraftVideoNode();
        const onModeChange = vi.fn();

        render(
            <CanvasVideoDraftActions
                node={node}
                config={config}
                mode="draft"
                onModeChange={onModeChange}
                selectedResolution="1080p"
                onResolutionChange={vi.fn()}
                upgrading={false}
                onUpgrade={vi.fn()}
            />,
        );

        const draftBtn = screen.getByRole("button", { name: "继续生成样片" });
        const finalBtn = screen.getByRole("button", { name: "生成成片" });
        expect(draftBtn).toHaveAttribute("aria-pressed", "true");
        expect(finalBtn).toHaveAttribute("aria-pressed", "false");
        expect(screen.queryByText("升级为正式成片")).toBeNull();

        fireEvent.click(finalBtn);
        expect(onModeChange).toHaveBeenCalledWith("final");
    });

    test("mode=final 渲染多分辨率按钮组、时效提示与生成成片主按钮，支持切分辨率并提交升级", () => {
        const config = makeDraftConfig(["720p", "1080p", "4k"]);
        const node = makeDraftVideoNode();
        const onModeChange = vi.fn();
        const onResolutionChange = vi.fn();
        const onUpgrade = vi.fn();
        const onClose = vi.fn();

        const { rerender } = render(
            <CanvasVideoDraftActions
                node={node}
                config={config}
                mode="final"
                onModeChange={onModeChange}
                selectedResolution="720p"
                onResolutionChange={onResolutionChange}
                upgrading={false}
                onUpgrade={onUpgrade}
                onClose={onClose}
            />,
        );

        expect(screen.getByText("样片具有时效性，建议确认效果后尽快升级成片")).toBeInTheDocument();
        const btn720 = screen.getByRole("button", { name: "720P" });
        const btn1080 = screen.getByRole("button", { name: "1080P" });
        const btn4k = screen.getByRole("button", { name: "4K" });
        expect(btn720).toHaveAttribute("aria-pressed", "true");
        expect(btn1080).toHaveAttribute("aria-pressed", "false");

        fireEvent.click(btn4k);
        expect(onResolutionChange).toHaveBeenCalledWith("4k");

        rerender(
            <CanvasVideoDraftActions
                node={node}
                config={config}
                mode="final"
                onModeChange={onModeChange}
                selectedResolution="4k"
                onResolutionChange={onResolutionChange}
                upgrading={false}
                onUpgrade={onUpgrade}
                onClose={onClose}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "生成 4K 成片" }));
        expect(onUpgrade).toHaveBeenCalledWith("4k");

        fireEvent.click(screen.getByRole("button", { name: "关闭" }));
        expect(onClose).toHaveBeenCalledTimes(1);

        fireEvent.click(screen.getByRole("button", { name: "继续生成样片" }));
        expect(onModeChange).toHaveBeenCalledWith("draft");
    });

    test("存在 videoDraftError 时醒目展示失败原因并支持原位重试", () => {
        const config = makeDraftConfig(["720p", "1080p"]);
        const node = makeDraftVideoNode({
            videoDraftError: "上游样片任务已过期，请稍后重试",
        });
        const onUpgrade = vi.fn();

        render(
            <CanvasVideoDraftActions
                node={node}
                config={config}
                mode="final"
                onModeChange={vi.fn()}
                selectedResolution="1080p"
                onResolutionChange={vi.fn()}
                upgrading={false}
                onUpgrade={onUpgrade}
            />,
        );

        expect(screen.getByRole("alert")).toHaveTextContent("上游样片任务已过期，请稍后重试");
        fireEvent.click(screen.getByRole("button", { name: "重试生成 1080P 成片" }));
        expect(onUpgrade).toHaveBeenCalledWith("1080p");
    });

    test("upgrading=true、节点锁定或无可用分辨率时禁用主按钮并阻止提交", () => {
        const config = makeDraftConfig(["720p", "1080p"]);
        const node = makeDraftVideoNode();
        const onUpgrade = vi.fn();

        const { rerender } = render(
            <CanvasVideoDraftActions
                node={node}
                config={config}
                mode="final"
                onModeChange={vi.fn()}
                selectedResolution="1080p"
                onResolutionChange={vi.fn()}
                upgrading={true}
                onUpgrade={onUpgrade}
            />,
        );

        const upgradingBtn = screen.getByRole("button", { name: /生成 1080P 成片/ }) as HTMLButtonElement;
        expect(upgradingBtn.disabled).toBe(true);
        expect((screen.getByRole("button", { name: "720P" }) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(upgradingBtn);
        expect(onUpgrade).not.toHaveBeenCalled();

        // 无可用成片分辨率时禁用并展示提示
        const noResConfig = makeDraftConfig([]);
        rerender(
            <CanvasVideoDraftActions
                node={node}
                config={noResConfig}
                mode="final"
                onModeChange={vi.fn()}
                selectedResolution=""
                onResolutionChange={vi.fn()}
                upgrading={false}
                onUpgrade={onUpgrade}
            />,
        );
        expect(screen.getByText("当前渠道未开放样片成片分辨率")).toBeInTheDocument();
        const disabledFinalBtn = screen.getAllByRole("button", { name: "生成成片" }).at(-1) as HTMLButtonElement;
        expect(disabledFinalBtn.disabled).toBe(true);
    });

    test("isUpgradeableVideoDraftNode 精准判定可升级样片节点并排除成片/非样片/缺源任务 ID 节点", () => {
        const config = makeDraftConfig(["720p", "1080p"]);
        expect(isUpgradeableVideoDraftNode(makeDraftVideoNode(), config)).toBe(true);
        expect(isUpgradeableVideoDraftNode(makeDraftVideoNode({ videoDraftStage: undefined, videoDraft: true }), config)).toBe(true);
        expect(isUpgradeableVideoDraftNode(makeDraftVideoNode({ videoDraftStage: "final_generating" }), config)).toBe(true);
        expect(isUpgradeableVideoDraftNode(makeDraftVideoNode({ videoDraftStage: "final_ready", videoDraft: false }), config)).toBe(false);
        expect(isUpgradeableVideoDraftNode(makeDraftVideoNode({ videoDraftStage: "draft_generating" }), config)).toBe(false);
        expect(isUpgradeableVideoDraftNode(makeDraftVideoNode({ videoDraftSourceTaskId: "", taskId: "" }), config)).toBe(false);
        expect(isUpgradeableVideoDraftNode(makeDraftVideoNode({ videoDraft: false, videoDraftStage: undefined }), config)).toBe(false);
    });
});

describe("canvas-generation-task-sync 样片状态迁移与失败回滚 (M4)", () => {
    test("样片生成任务成功完成时置 videoDraftStage=draft_ready 并记录 videoDraftSourceTaskId", () => {
        const config = makeDraftConfig(["720p", "1080p"]);
        const creatingNode = makeDraftVideoNode({
            content: undefined,
            storageKey: "",
            status: "loading",
            clientTaskId: "client-draft-1",
            taskId: "client-draft-1",
            videoDraft: true,
            videoDraftStage: "draft_generating",
            videoDraftSourceTaskId: undefined,
            videoDraftError: "旧错误应清空",
        });

        const next = applyCanvasVideoTaskUpdate(
            [creatingNode],
            creatingNode.id,
            {
                id: "server-draft-200",
                status: "succeeded",
                outputs: [{ outputIndex: 0, mediaType: "video", providerArtifactRef: "resource:draft-res-200" }],
                resultJson: JSON.stringify({
                    media: [{ mediaType: "video", dataUrl: "https://cdn.example/draft-200.mp4", storageKey: "resource:draft-res-200", mimeType: "video/mp4", durationMs: 5000 }],
                }),
            },
            config,
            Date.now() - 2000,
            { width: 360, height: 202 },
            "client-draft-1",
            undefined,
            "proj-1",
        );

        const updated = next[0]!;
        expect(updated.metadata?.status).toBe("success");
        expect(updated.metadata?.videoDraft).toBe(true);
        expect(updated.metadata?.videoDraftStage).toBe("draft_ready");
        expect(updated.metadata?.videoDraftSourceTaskId).toBe("server-draft-200");
        expect(updated.metadata?.videoDraftError).toBeUndefined();
    });

    test("原地升成片成功时推进至 final_ready 并保留原样片在 mediaVersions 历史中", () => {
        const config = makeDraftConfig(["720p", "1080p"]);
        const draftReadyNode = makeDraftVideoNode();
        const versionFields = mediaVersionFieldsBeforeReplace(draftReadyNode);
        const upgradingNode: CanvasNodeData = {
            ...draftReadyNode,
            metadata: {
                ...draftReadyNode.metadata,
                ...versionFields,
                status: "loading",
                content: undefined,
                storageKey: "",
                clientTaskId: "client-final-1",
                taskId: "server-final-300",
                mode: "draft",
                videoDraft: false,
                videoDraftStage: "final_generating",
                videoDraftSourceTaskId: "task-draft-100",
                videoDraftResolution: "1080p",
                videoDraftError: undefined,
            },
        };

        const next = applyCanvasVideoTaskUpdate(
            [upgradingNode],
            upgradingNode.id,
            {
                id: "server-final-300",
                status: "succeeded",
                outputs: [{ outputIndex: 0, mediaType: "video", providerArtifactRef: "resource:final-1080p" }],
                resultJson: JSON.stringify({
                    media: [{ mediaType: "video", dataUrl: "https://cdn.example/final-1080p.mp4", storageKey: "resource:final-1080p", mimeType: "video/mp4", durationMs: 5000 }],
                }),
            },
            config,
            Date.now() - 3000,
            { width: 360, height: 202 },
            "client-final-1",
            undefined,
            "proj-1",
        );

        const updated = next[0]!;
        expect(updated.metadata?.status).toBe("success");
        expect(updated.metadata?.videoDraft).toBe(false);
        expect(updated.metadata?.videoDraftStage).toBe("final_ready");
        expect(updated.metadata?.videoDraftResolution).toBe("1080p");
        expect(updated.metadata?.videoDraftSourceTaskId).toBeUndefined();
        expect(updated.metadata?.videoDraftError).toBeUndefined();
        expect(updated.metadata?.mode).toBeUndefined();
        // 原样片与新成片均已保留在 mediaVersions 历史中
        expect(updated.metadata?.mediaVersions?.length).toBe(2);
        expect(updated.metadata?.mediaVersions?.[0]?.media.storageKey).toBe("resource:draft-480p");
        expect(updated.metadata?.mediaVersions?.[1]?.media.storageKey).toBe("resource:final-1080p");
    });

    test("原地升成片失败时执行 restoreVideoDraftAfterUpgradeFailure，恢复原样片画面与源 taskId 并写入 videoDraftError", () => {
        const config = makeDraftConfig(["720p", "1080p"]);
        const draftReadyNode = makeDraftVideoNode();
        const versionFields = mediaVersionFieldsBeforeReplace(draftReadyNode);
        const previousMedia = {
            content: "https://cdn.example/draft-480p.mp4",
            storageKey: "resource:draft-480p",
            videoPreview: "https://cdn.example/draft-480p.jpg",
            naturalWidth: 854,
            naturalHeight: 480,
            durationMs: 5_000,
            taskId: "task-draft-100",
            videoDraftSourceTaskId: "task-draft-100",
        };
        const upgradingNode: CanvasNodeData = {
            ...draftReadyNode,
            metadata: {
                ...draftReadyNode.metadata,
                ...versionFields,
                status: "loading",
                content: undefined,
                storageKey: "",
                previewContent: undefined,
                clientTaskId: "client-final-fail",
                taskId: "server-final-400",
                videoDraft: false,
                videoDraftStage: "final_generating",
                videoDraftSourceTaskId: "task-draft-100",
                videoDraftResolution: "1080p",
            },
        };

        const next = applyCanvasVideoTaskUpdate(
            [upgradingNode],
            upgradingNode.id,
            {
                id: "server-final-400",
                status: "failed",
                error: { message: "上游成片任务审核未通过" },
            },
            config,
            Date.now() - 4000,
            { width: 360, height: 202 },
            "client-final-fail",
            previousMedia,
            "proj-1",
        );

        const rolledBack = next[0]!;
        expect(rolledBack.metadata?.status).toBe("success");
        expect(rolledBack.metadata?.videoDraft).toBe(true);
        expect(rolledBack.metadata?.videoDraftStage).toBe("draft_ready");
        expect(rolledBack.metadata?.videoDraftError).toBe("上游成片任务审核未通过");
        expect(rolledBack.metadata?.taskId).toBe("task-draft-100");
        expect(rolledBack.metadata?.videoDraftSourceTaskId).toBe("task-draft-100");
        expect(rolledBack.metadata?.content).toBe("https://cdn.example/draft-480p.mp4");
        expect(rolledBack.metadata?.storageKey).toBe("resource:draft-480p");
        expect(rolledBack.metadata?.previewContent).toBe("https://cdn.example/draft-480p.jpg");
        expect(rolledBack.metadata?.naturalWidth).toBe(854);
        expect(rolledBack.metadata?.naturalHeight).toBe(480);
        expect(rolledBack.metadata?.durationMs).toBe(5_000);
        expect(rolledBack.metadata?.errorDetails).toBeUndefined();
    });

    test("restoreVideoDraftAfterUpgradeFailure 在刷新无内存 previousMedia 时也能从 currentMediaVersionId 还原样片与源 taskId", () => {
        const draftReadyNode = makeDraftVideoNode();
        const versionFields = mediaVersionFieldsBeforeReplace(draftReadyNode);
        const restored = restoreVideoDraftAfterUpgradeFailure(
            {
                ...draftReadyNode.metadata,
                ...versionFields,
                status: "error",
                content: undefined,
                storageKey: "",
                previewContent: undefined,
                taskId: "server-final-500",
                videoDraft: false,
                videoDraftStage: "final_generating",
                videoDraftSourceTaskId: "task-draft-100",
            },
            "连接超时",
        );

        expect(restored.status).toBe("success");
        expect(restored.videoDraft).toBe(true);
        expect(restored.videoDraftStage).toBe("draft_ready");
        expect(restored.videoDraftError).toBe("连接超时");
        expect(restored.taskId).toBe("task-draft-100");
        expect(restored.videoDraftSourceTaskId).toBe("task-draft-100");
        expect(restored.content).toBe("https://cdn.example/draft-480p.mp4");
        expect(restored.storageKey).toBe("resource:draft-480p");
        expect(restored.previewContent).toBe("https://cdn.example/draft-480p.jpg");
    });
});

describe("CanvasNodePromptPanel 样片升级条接线与 videoDraftReferenceOnly (M4)", () => {
    beforeEach(() => {
        effectiveConfigMock.current = makeDraftConfig(["720p", "1080p"]);
    });

    test("可升级样片节点默认进入 final 精简升级卡片并通知面板宽度 300px，切回 draft 恢复默认宽并展开 Prompt 区", () => {
        const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const node = makeDraftVideoNode();
        const onUpgradeVideoDraft = vi.fn();
        const onCompactPanelWidthChange = vi.fn();
        const onConfigChange = vi.fn();

        const { unmount } = render(
            <QueryClientProvider client={queryClient}>
                <CanvasNodePromptPanel
                    node={node}
                    projectId="proj-1"
                    onPromptChange={vi.fn()}
                    onConfigChange={onConfigChange}
                    onGenerate={vi.fn()}
                    onStop={vi.fn()}
                    onUpgradeVideoDraft={onUpgradeVideoDraft}
                    onCompactPanelWidthChange={onCompactPanelWidthChange}
                />
            </QueryClientProvider>,
        );

        // 默认进入 final 升级卡片，通知宿主面板宽度收敛至 300px
        expect(screen.getByText("升级为正式成片")).toBeInTheDocument();
        expect(onCompactPanelWidthChange).toHaveBeenLastCalledWith(300);

        // 点击 1080P 并提交升级
        fireEvent.click(screen.getByRole("button", { name: "1080P" }));
        fireEvent.click(screen.getByRole("button", { name: "生成 1080P 成片" }));
        expect(onUpgradeVideoDraft).toHaveBeenCalledWith(node, "1080p");

        // 切回「继续生成样片」恢复默认宽度并展开 Prompt 面板
        fireEvent.click(screen.getByRole("button", { name: "继续生成样片" }));
        expect(onCompactPanelWidthChange).toHaveBeenLastCalledWith(undefined);
        expect(screen.queryByText("升级为正式成片")).toBeNull();
        expect(screen.getByRole("button", { name: "生成" })).toBeInTheDocument();

        unmount();
        expect(onCompactPanelWidthChange).toHaveBeenLastCalledWith(undefined);
    });

    test("开启样片模式且模型支持 referenceOnly 时，仅凭参考图无提示词可放行提交并补占位词「生成样片」", () => {
        const draftEmptyNode: CanvasNodeData = {
            id: "video-ref-only",
            type: CanvasNodeType.Video,
            title: "视频节点",
            position: { x: 0, y: 0 },
            width: 360,
            height: 202,
            metadata: {
                status: "idle",
                model: "seedance-2.5",
                channelId: "ch-seedance",
                videoDraft: true,
                mode: "draft",
                prompt: "",
                composerContent: "",
            },
        };
        const refImageNode: CanvasNodeData = {
            id: "img-ref-1",
            type: CanvasNodeType.Image,
            title: "参考图 1",
            position: { x: -300, y: 0 },
            width: 240,
            height: 240,
            metadata: {
                content: "https://cdn.example/ref.png",
                storageKey: "resource:img-ref-1",
                status: "success",
            },
        };
        const onConfigChange = vi.fn();
        const onGenerate = vi.fn();

        const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={queryClient}>
                <CanvasNodePromptPanel
                    node={draftEmptyNode}
                    projectId="proj-1"
                    connectedNodes={[refImageNode]}
                    onPromptChange={vi.fn()}
                    onConfigChange={onConfigChange}
                    onGenerate={onGenerate}
                    onStop={vi.fn()}
                />
            </QueryClientProvider>,
        );

        const submitBtn = screen.getByRole("button", { name: "生成" }) as HTMLButtonElement;
        expect(submitBtn.disabled).toBe(false);

        fireEvent.click(submitBtn);
        expect(onConfigChange).toHaveBeenCalledWith(
            "video-ref-only",
            expect.objectContaining({ videoDraft: true, mode: "draft", videoDraftReferenceOnly: true }),
        );
        expect(onGenerate).toHaveBeenCalledWith("video-ref-only", "video", "生成样片");
    });
});
