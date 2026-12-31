// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { CanvasAgentActionCard as ActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import { resolveCanvasInteraction } from "../core/canvas-approval-policy";
import { CanvasInteractionApproval } from "./canvas-interaction-approval";

vi.mock("@/shared/stores/use-theme-store", () => ({
    useThemeStore: (selector: (s: { theme: "light" }) => unknown) => selector({ theme: "light" }),
}));
vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: (selector: (s: { publicSettings?: unknown; catalogStatus?: string; isPublicSettingsLoading?: boolean; loadPublicSettings?: () => void }) => unknown) =>
        selector({
            publicSettings: { features: { frontendModelsEnabled: false, creditsEnabled: true } },
            catalogStatus: "ready",
            isPublicSettingsLoading: false,
            loadPublicSettings: vi.fn(),
        }),
    useEffectiveConfig: () => ({
        publicChannels: [
            {
                id: "ch-1",
                name: "主渠道",
                enabled: true,
                models: ["img-m", "vid-m", "aud-m"],
                modelCosts: [
                    {
                        model: "img-m",
                        displayName: "图片模型",
                        capability: "image",
                        capabilityConfig: {
                            version: 1,
                            image: {
                                size: { parameter: "aspectRatio", values: ["1:1", "16:9"], default: "1:1", allowCustom: false },
                                resolution: { supported: true, values: ["1K", "2K"], default: "1K" },
                                quality: { supported: true, values: ["standard", "high"], default: "standard" },
                                transparentBackground: { supported: false, default: false },
                                maxOutputs: 4,
                            },
                        },
                    },
                    {
                        model: "vid-m",
                        displayName: "视频模型",
                        capability: "video",
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                defaultOperation: "text_to_video",
                                ratios: ["16:9", "9:16"],
                                defaultRatio: "16:9",
                                resolutions: ["720p", "1080p"],
                                defaultResolution: "720p",
                                duration: { selection: "enum", values: [5, 10], default: 5 },
                                generateAudio: { supported: true, default: false },
                            },
                        },
                    },
                    { model: "aud-m", displayName: "音频模型", capability: "audio" },
                ],
            },
            {
                id: "public-logical-models",
                name: "逻辑模型",
                enabled: true,
                models: ["logical-vid-1"],
                modelCosts: [
                    {
                        model: "logical-vid-1",
                        displayName: "逻辑视频模型",
                        capability: "video",
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["text_to_video"],
                                defaultOperation: "text_to_video",
                                ratios: ["16:9", "9:16"],
                                defaultRatio: "16:9",
                                resolutions: ["720p", "1080p"],
                                defaultResolution: "1080p",
                                duration: { selection: "enum", values: [5, 10], default: 5 },
                            },
                        },
                    },
                ],
            },
        ],
    }),
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (s: { user: { id: string } }) => unknown) => selector({ user: { id: "u1" } }),
}));
vi.mock("@/shared/stores/use-plugin-store", () => ({
    usePluginStore: (selector: (s: { runtimeStatuses: Record<string, unknown> }) => unknown) => selector({ runtimeStatuses: {} }),
}));
vi.mock("../hooks/use-stable-canvas-selectable-nodes", () => ({
    useStableCanvasSelectableNodes: () => [
        { id: "node-1", title: "雨夜镜头1", type: "video" },
        { id: "node-2", title: "雨夜镜头2", type: "video" },
    ],
}));

afterEach(cleanup);

function buildBatchPendingModel(mode: "video" | "audio" = "video") {
    const waiting: NonNullable<CanvasAgentWork["waiting"]> = {
        id: "w-batch",
        runtime: "api",
        kind: "approval",
        runId: "run-b",
        callId: "call-b",
        tool: "generate_media_batch",
        formId: "ap-batch",
        formVersion: 1,
        status: "waiting",
        canResume: false,
    };
    const card: ActionCard = {
        intent: {
            projectId: "p1",
            conversationId: "c1",
            runtime: "api",
            runId: "run-b",
            callId: "call-b",
            tool: "generate_media_batch",
            stage: "media",
            version: 1,
            digest: "digest-b",
            revision: 3,
            command: JSON.stringify({
                batchId: "batch-1",
                mode,
                totalItems: 2,
                concurrency: 2,
                canary: true,
                capMicrocredits: 4_000_000,
                summary: `批量生成 2 项 ${mode}`,
                model: mode === "video" ? "vid-m" : "aud-m",
                channelId: "ch-1",
                items: [
                    { index: 0, nodeId: "node-1", title: "镜头1" },
                    { index: 1, nodeId: "node-2", title: "镜头2" },
                ],
            }),
        },
        approval: { approvalId: "ap-batch", state: "pending", expiresAt: "2030-01-01T00:00:00Z" },
        attempt: { state: "waiting" },
    };
    const resolution = resolveCanvasInteraction({
        scope: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" },
        work: { version: 3, waiting },
        actions: [card],
        run: {
            runId: "run-b",
            projectId: "p1",
            conversationId: "c1",
            waitingCall: {
                waitingCallId: "w-batch",
                runtime: "api",
                kind: "approval",
                callId: "call-b",
                tool: "generate_media_batch",
                formId: "ap-batch",
                formVersion: 1,
                status: "waiting",
            },
            toolEvents: [{ id: "call-b", name: "generate_media_batch", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-batch", waitingCallId: "w-batch", formVersion: 1 }],
        },
        now: Date.parse("2026-01-01T00:00:00Z"),
    });
    return resolution.pending!;
}

describe("CanvasInteractionApproval 批量媒体审批卡", () => {
    it("展示批量条数/并发/试跑/封顶预算，详情支持点击定位画布节点，视频调参展示视频参数与视频模型", () => {
        const onFocusNode = vi.fn();
        const model = buildBatchPendingModel("video");

        render(
            <CanvasInteractionApproval
                model={model}
                projectId="p1"
                pending={false}
                onDecide={vi.fn()}
                onRequote={vi.fn().mockResolvedValue(undefined)}
                onFocusNode={onFocusNode}
            />,
        );

        expect(screen.getByText("批量生成视频（共 2 项）")).toBeTruthy();
        expect(screen.getByText("并发 2")).toBeTruthy();
        expect(screen.getByText("先试跑第 1 项")).toBeTruthy();
        expect(screen.getByText(/总额封顶 4 积分/)).toBeTruthy();

        // 默认直接展开详情列表与调参区，不再需要点击「详情」或「调参重算」
        expect(screen.queryByRole("button", { name: "详情" })).toBeNull();
        expect(screen.queryByRole("button", { name: "调参重算" })).toBeNull();
        const focusButtons = screen.getAllByRole("button", { name: "定位" });
        expect(focusButtons).toHaveLength(2);
        fireEvent.click(focusButtons[0]!);
        expect(onFocusNode).toHaveBeenCalledWith("node-1");

        // 视频模式由 ContractVideoSettingsPanel 展示能力合同中的分辨率与时长（秒），不展示音频声音
        expect(screen.getByText("分辨率")).toBeTruthy();
        expect(screen.getByText("时长（秒）")).toBeTruthy();
        expect(screen.queryByText("声音")).toBeNull();
    });

    it("音频批量审批卡调参由 ContractAudioSettingsPanel 展示声音与格式等音频参数", () => {
        const model = buildBatchPendingModel("audio");

        render(
            <CanvasInteractionApproval
                model={model}
                projectId="p1"
                pending={false}
                onDecide={vi.fn()}
                onRequote={vi.fn().mockResolvedValue(undefined)}
            />,
        );

        // 音频模式直接复用共享 ContractAudioSettingsPanel 展示声音、格式与语速
        expect(screen.getByText("声音")).toBeTruthy();
        expect(screen.getByText("格式")).toBeTruthy();
        expect(screen.queryByText("分辨率")).toBeNull();
    });

    it("画布批量修改审批采用方案 A 极简风格：移除冗余副标题与参数/画布版本行，且连线自动解析新建节点标题不暴露裸 ID", () => {
        const waiting = {
            id: "wc-canvas-1",
            runtime: "api" as const,
            kind: "approval" as const,
            runId: "run-canvas-1",
            callId: "call-canvas-1",
            tool: "apply_canvas_batch",
            formId: "ap-canvas-1",
            formVersion: 1,
            status: "waiting" as const,
            canResume: false,
        };
        const batchCard = {
            intent: {
                projectId: "p1",
                conversationId: "c1",
                runtime: "api" as const,
                runId: "run-canvas-1",
                callId: "call-canvas-1",
                tool: "apply_canvas_batch",
                stage: "canvas" as const,
                version: 1,
                digest: "digest-canvas-1",
                revision: 12,
                command: JSON.stringify({
                    operations: [
                        { type: "create_node", node: { id: "text-1798513041637064000-02a1f679", title: "视频提示词 | 5s 首帧图生视频" } },
                        { type: "create_connection", fromNodeId: "img-src-1", toNodeId: "text-1798513041637064000-02a1f679" },
                    ],
                }),
            },
            approval: { approvalId: "ap-canvas-1", state: "pending" as const, expiresAt: "2030-01-01T00:00:00Z" },
            attempt: { state: "waiting" as const },
        };
        const resolution = resolveCanvasInteraction({
            scope: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" },
            work: { version: 1, waiting },
            actions: [batchCard],
            run: {
                runId: "run-canvas-1",
                projectId: "p1",
                conversationId: "c1",
                waitingCall: {
                    waitingCallId: "wc-canvas-1",
                    runtime: "api",
                    kind: "approval",
                    callId: "call-canvas-1",
                    tool: "apply_canvas_batch",
                    formId: "ap-canvas-1",
                    formVersion: 1,
                    status: "waiting",
                },
                toolEvents: [
                    { id: "call-canvas-1", name: "apply_canvas_batch", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-canvas-1", waitingCallId: "wc-canvas-1", formVersion: 1 },
                ],
            },
            now: Date.parse("2026-01-01T00:00:00Z"),
        });

        render(
            <CanvasInteractionApproval
                model={resolution.pending!}
                projectId="p1"
                pending={false}
                onDecide={vi.fn()}
                onRequote={vi.fn().mockResolvedValue(undefined)}
            />,
        );

        // 不展示冗余副标题与提示废话，且明细默认直接展开
        expect(screen.queryByText(/共 2 项画布修改/)).toBeNull();
        expect(screen.queryByText(/涉及 2 项操作/)).toBeNull();
        expect(screen.queryByRole("button", { name: "详情" })).toBeNull();

        // 连线应解析出新建节点可读标题，不暴露裸 UUID，且不渲染参数版本/画布版本行
        expect(document.body.textContent).toContain("视频提示词 | 5s 首帧图生视频");
        expect(document.body.textContent).not.toContain("text-1798513041637064000-02a1f679");
        expect(document.body.textContent).not.toContain("参数版本");
        expect(document.body.textContent).not.toContain("画布版本");
        expect(document.querySelector("[data-approval-countdown]")).toBeTruthy();
    });

    it("批量审批卡调参：仅读 command.selection 零脏 modelKey、切回默认输出 clearKeys、视频画幅含默认项、audioSpeed 校验并按数值提交", async () => {
        const onRequote = vi.fn().mockResolvedValue(undefined);
        const waiting: NonNullable<CanvasAgentWork["waiting"]> = {
            id: "w-batch-logical",
            runtime: "api",
            kind: "approval",
            runId: "run-bl",
            callId: "call-bl",
            tool: "generate_media_batch",
            formId: "ap-bl",
            formVersion: 1,
            status: "waiting",
            canResume: false,
        };
        const videoCard: ActionCard = {
            intent: {
                projectId: "p1",
                conversationId: "c1",
                runtime: "api",
                runId: "run-bl",
                callId: "call-bl",
                tool: "generate_media_batch",
                stage: "media",
                version: 1,
                digest: "digest-bl",
                revision: 3,
                command: JSON.stringify({
                    batchId: "batch-logical",
                    mode: "video",
                    totalItems: 2,
                    concurrency: 2,
                    canary: false,
                    capMicrocredits: 2_000_000,
                    displayModelName: "展示名-不应写入modelKey",
                    selection: { logicalModelId: "logical-vid-1" },
                    args: { size: "16:9", vquality: "1080p", seconds: 5 },
                    items: [{ index: 0, nodeId: "node-1", title: "镜头1" }],
                }),
            },
            approval: { approvalId: "ap-bl", state: "pending", expiresAt: "2030-01-01T00:00:00Z" },
            attempt: { state: "waiting" },
        };
        const resolution = resolveCanvasInteraction({
            scope: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" },
            work: { version: 3, waiting },
            actions: [videoCard],
            run: {
                runId: "run-bl",
                projectId: "p1",
                conversationId: "c1",
                waitingCall: {
                    waitingCallId: "w-batch-logical",
                    runtime: "api",
                    kind: "approval",
                    callId: "call-bl",
                    tool: "generate_media_batch",
                    formId: "ap-bl",
                    formVersion: 1,
                    status: "waiting",
                },
                toolEvents: [{ id: "call-bl", name: "generate_media_batch", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-bl", waitingCallId: "w-batch-logical", formVersion: 1 }],
            },
            now: Date.parse("2026-01-01T00:00:00Z"),
        });

        render(
            <CanvasInteractionApproval
                model={resolution.pending!}
                projectId="p1"
                pending={false}
                onDecide={vi.fn()}
                onRequote={onRequote}
            />,
        );

        // 点击「清除画幅覆盖」恢复批量每项各自默认，输出 clearKeys 且保持 logicalModelId 无脏 modelKey
        fireEvent.click(screen.getByRole("button", { name: "清除画幅覆盖" }));

        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));
        await vi.waitFor(() => expect(onRequote).toHaveBeenCalledTimes(1));

        const call = onRequote.mock.calls[0]?.[0];
        expect(call.selection).toEqual({ logicalModelId: "logical-vid-1" });
        expect(call.selection.modelKey).toBeUndefined();
        expect(call.args.size).toBeUndefined();
        expect(call.args.clearKeys).toContain("size");

        // 音频批量：点击共享面板的 1.25x 语速预设，按数值类型提交
        cleanup();
        onRequote.mockClear();
        const audioModel = buildBatchPendingModel("audio");
        render(
            <CanvasInteractionApproval
                model={audioModel}
                projectId="p1"
                pending={false}
                onDecide={vi.fn()}
                onRequote={onRequote}
            />,
        );
        fireEvent.click(screen.getByText("1.25x"));
        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));
        await vi.waitFor(() => expect(onRequote).toHaveBeenCalledTimes(1));
        expect(onRequote.mock.calls[0]?.[0]?.args?.audioSpeed).toBe(1.25);
    });

    it("单张媒体审批保留点击定位目标占位节点入口", () => {
        const onFocusNode = vi.fn();
        const waiting: NonNullable<CanvasAgentWork["waiting"]> = {
            id: "w-single-media",
            runtime: "api",
            kind: "approval",
            runId: "run-sm",
            callId: "call-sm",
            tool: "generate_image",
            formId: "ap-sm",
            formVersion: 1,
            status: "waiting",
            canResume: false,
        };
        const singleCard: ActionCard = {
            intent: {
                projectId: "p1",
                conversationId: "c1",
                runtime: "api",
                runId: "run-sm",
                callId: "call-sm",
                tool: "generate_image",
                stage: "media",
                version: 1,
                digest: "digest-sm",
                revision: 2,
                command: JSON.stringify({
                    operations: [{ type: "patch_node", id: "node-1", patch: { status: "loading" } }],
                    request: { NodeID: "node-1", Prompt: "赛博霓虹街道" },
                    price: { model: "img-m", amountMicrocredits: 1_000_000 },
                }),
            },
            approval: { approvalId: "ap-sm", state: "pending", expiresAt: "2030-01-01T00:00:00Z" },
            attempt: { state: "waiting" },
        };
        const resolution = resolveCanvasInteraction({
            scope: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" },
            work: { version: 2, waiting },
            actions: [singleCard],
            run: {
                runId: "run-sm",
                projectId: "p1",
                conversationId: "c1",
                waitingCall: {
                    waitingCallId: "w-single-media",
                    runtime: "api",
                    kind: "approval",
                    callId: "call-sm",
                    tool: "generate_image",
                    formId: "ap-sm",
                    formVersion: 1,
                    status: "waiting",
                },
                toolEvents: [{ id: "call-sm", name: "generate_image", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-sm", waitingCallId: "w-single-media", formVersion: 1 }],
            },
            now: Date.parse("2026-01-01T00:00:00Z"),
        });

        render(
            <CanvasInteractionApproval
                model={resolution.pending!}
                projectId="p1"
                pending={false}
                onDecide={vi.fn()}
                onRequote={vi.fn().mockResolvedValue(undefined)}
                onFocusNode={onFocusNode}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "定位目标节点" }));
        expect(onFocusNode).toHaveBeenCalledWith("node-1");
    });

    it("渲染 stage=bridge 本机设备操作审批卡：展示操作预览并强制禁用「本会话自动允许」", () => {
        const waiting: NonNullable<CanvasAgentWork["waiting"]> = {
            id: "w-bridge-1",
            runtime: "api",
            kind: "approval",
            runId: "run-br",
            callId: "call-br",
            tool: "bridge_submit_job",
            formId: "ap-br",
            formVersion: 1,
            status: "waiting",
            canResume: false,
        };
        const bridgeCard: ActionCard = {
            intent: {
                projectId: "p1",
                conversationId: "c1",
                runtime: "api",
                runId: "run-br",
                callId: "call-br",
                tool: "bridge_submit_job",
                stage: "bridge",
                version: 1,
                digest: "digest-br",
                revision: 2,
                command: JSON.stringify({
                    action: "submit",
                    callHash: "sha256:abc123",
                    jobInput: {
                        deviceId: "dev-mac-1",
                        command: "mcp.call",
                        summary: "调用本地 Blender 渲染产品主图",
                        timeoutSec: 180,
                    },
                    preview: {
                        kind: "bridge",
                        title: "提交本机 Bridge 任务 · mcp.call",
                        description: "该操作将在你绑定的本地电脑上执行受控命令，请确认设备与参数无误。",
                        items: [
                            {
                                operation: "mcp.call",
                                summary: "调用本地 Blender 渲染产品主图",
                                details: { deviceId: "dev-mac-1", timeoutSec: 180 },
                            },
                        ],
                    },
                }),
            },
            approval: { approvalId: "ap-br", state: "pending", expiresAt: "2030-01-01T00:00:00Z" },
            attempt: { state: "waiting" },
        };

        const resolution = resolveCanvasInteraction({
            scope: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" },
            work: { version: 3, waiting },
            actions: [bridgeCard],
            run: {
                runId: "run-br",
                projectId: "p1",
                conversationId: "c1",
                waitingCall: {
                    waitingCallId: "w-bridge-1",
                    runtime: "api",
                    kind: "approval",
                    callId: "call-br",
                    tool: "bridge_submit_job",
                    formId: "ap-br",
                    formVersion: 1,
                    status: "waiting",
                },
                toolEvents: [
                    {
                        id: "call-br",
                        name: "bridge_submit_job",
                        status: "pending",
                        pendingCode: "waiting_approval",
                        approvalId: "ap-br",
                        waitingCallId: "w-bridge-1",
                        formVersion: 1,
                    },
                ],
            },
            now: Date.parse("2026-01-01T00:00:00Z"),
        });

        const onDecide = vi.fn();
        render(
            <CanvasInteractionApproval
                model={resolution.pending!}
                projectId="p1"
                pending={false}
                onDecide={onDecide}
                onRequote={vi.fn().mockResolvedValue(undefined)}
                onAllowSessionAuto={vi.fn().mockResolvedValue(undefined)}
            />,
        );

        expect(screen.getByText("提交本机 Bridge 任务 · mcp.call")).toBeTruthy();
        expect(screen.getByText("调用本地 Blender 渲染产品主图")).toBeTruthy();
        expect(screen.queryByRole("button", { name: "本会话自动允许" })).toBeNull();

        fireEvent.click(screen.getByRole("button", { name: "批准本机执行" }));
        expect(onDecide).toHaveBeenCalledWith(resolution.pending, "approved");
    });
});
