import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp } from "antd";
import { beforeEach, describe, expect, test, vi } from "vitest";

const undoApi = vi.hoisted(() => ({
    undoAgentCanvasStep: vi.fn(),
}));
const runtimeBridge = vi.hoisted(() => ({
    applyRemoteAgentCanvasChange: vi.fn(),
    hasRemoteUserDataSyncSession: vi.fn(() => true),
}));

vi.mock("@/features/canvas/services/api/agent-run", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/features/canvas/services/api/agent-run")>();
    return { ...actual, undoAgentCanvasStep: undoApi.undoAgentCanvasStep };
});
vi.mock("@/shared/runtime-bridge", () => runtimeBridge);
vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key?: string, fallback?: string) => fallback || "",
}));

import { CanvasNodeType, type CanvasAgentToolEvent } from "@/shared/types/canvas";
import { CanvasAssistantApiContext } from "./assistant-ui-context";
import { CanvasThreadNodeIndexProvider, type CanvasNodeChipSummary } from "./assistant-ui-thread-markdown";
import { CanvasTurnChangesCard } from "./canvas-turn-changes-card";

function makeNode(id: string, title: string, type = CanvasNodeType.Image): CanvasNodeChipSummary {
    return {
        id,
        type,
        title,
        previewUrl: type === CanvasNodeType.Image ? `data:image/png;base64,${id}` : undefined,
        spec: type === CanvasNodeType.Image ? "16:9" : undefined,
    };
}

describe("CanvasTurnChangesCard", () => {
    beforeEach(() => {
        undoApi.undoAgentCanvasStep.mockReset();
        runtimeBridge.applyRemoteAgentCanvasChange.mockReset();
        runtimeBridge.applyRemoteAgentCanvasChange.mockResolvedValue("reloaded");
    });

    test("按一行一个单列行展示本轮画布变更节点，跳过只读工具并支持定位单个、定位全部与单步撤销", async () => {
        const hash = "a".repeat(64);
        undoApi.undoAgentCanvasStep.mockResolvedValue({
            accepted: true,
            canvasId: "canvas-1",
            stepId: "call-2",
            snapshotHash: hash,
            revision: 9,
        });

        const nodes = new Map<string, CanvasNodeChipSummary>([
            ["n1", makeNode("n1", "分镜 1 · 霓虹巷口")],
            ["n2", makeNode("n2", "分镜 2 · 雨滴特写")],
            ["n-read", makeNode("n-read", "脚本节点", CanvasNodeType.Text)],
        ]);
        const events: CanvasAgentToolEvent[] = [
            { id: "call-read", name: "get_node", status: "completed", outcome: "completed", nodeId: "n-read" },
            { id: "call-1", name: "generate_image", status: "completed", outcome: "executed", nodeId: "n1" },
            {
                id: "call-2",
                name: "generate_image",
                status: "completed",
                outcome: "executed",
                nodeId: "n2",
                undo: { runId: "run-1", canvasId: "canvas-1", stepId: "call-2", expectedSnapshotHash: hash },
                undoStatus: "applied",
            },
        ];

        const onFocusNode = vi.fn();
        const onFocusNodes = vi.fn();
        const onMarkToolEventUndone = vi.fn();

        render(
            <AntdApp>
                <CanvasAssistantApiContext.Provider
                    value={{
                        projectId: "canvas-1",
                        conversationId: "conv-1",
                        selectedNodeCount: 0,
                        onFocusNode,
                        onFocusNodes,
                        reloadDisabled: false,
                        hasPendingInteraction: false,
                        history: { receipts: [], answer: undefined, answerHost: undefined },
                        getRunToolEvents: () => events,
                        onMarkToolEventUndone,
                    }}
                >
                    <CanvasThreadNodeIndexProvider nodeById={nodes}>
                        <CanvasTurnChangesCard messageId="m1" runId="run-1" messageToolEvents={events} />
                    </CanvasThreadNodeIndexProvider>
                </CanvasAssistantApiContext.Provider>
            </AntdApp>,
        );

        // 只展示 2 个变更节点，跳过 get_node
        expect(screen.getByText("本轮画布变更")).toBeTruthy();
        expect(screen.queryByText(/2 个节点/)).toBeNull();
        expect(screen.queryByText("脚本节点")).toBeNull();
        expect(screen.getByText("分镜 1 · 霓虹巷口")).toBeTruthy();
        expect(screen.getByText("分镜 2 · 雨滴特写")).toBeTruthy();

        // 点击单节点定位 & 定位全部
        fireEvent.click(screen.getByText("分镜 1 · 霓虹巷口"));
        expect(onFocusNode).toHaveBeenCalledWith("n1");
        fireEvent.click(screen.getByRole("button", { name: "定位全部" }));
        expect(onFocusNodes).toHaveBeenCalledWith(["n1", "n2"]);

        // 点击撤销上一步走同源 CAS 接口并同步刷新画布
        fireEvent.click(screen.getByRole("button", { name: "撤销上一步" }));
        await waitFor(() => expect(undoApi.undoAgentCanvasStep).toHaveBeenCalledWith("run-1", {
            stepId: "call-2",
            expectedSnapshotHash: hash,
        }));
        await waitFor(() => expect(onMarkToolEventUndone).toHaveBeenCalledWith("m1", "call-2"));
        expect(runtimeBridge.applyRemoteAgentCanvasChange).toHaveBeenCalledWith("canvas-1", {
            canvasId: "canvas-1",
            projectId: "canvas-1",
            revision: 9,
            source: "agent_undo",
        });
    });

    test("变更节点超过 4 个时默认折叠其余项，点击可展开全部", () => {
        const nodes = new Map<string, CanvasNodeChipSummary>(
            [1, 2, 3, 4, 5].map((i) => [`n${i}`, makeNode(`n${i}`, `分镜 ${i}`)]),
        );
        const events: CanvasAgentToolEvent[] = [
            { id: "call-batch", name: "apply_canvas_batch", status: "completed", outcome: "executed", nodeIds: ["n1", "n2", "n3", "n4", "n5"] },
        ];

        render(
            <AntdApp>
                <CanvasAssistantApiContext.Provider
                    value={{
                        projectId: "canvas-1",
                        conversationId: "conv-1",
                        selectedNodeCount: 0,
                        onFocusNode: vi.fn(),
                        onFocusNodes: vi.fn(),
                        reloadDisabled: false,
                        hasPendingInteraction: false,
                        history: { receipts: [], answer: undefined, answerHost: undefined },
                        getRunToolEvents: () => events,
                    }}
                >
                    <CanvasThreadNodeIndexProvider nodeById={nodes}>
                        <CanvasTurnChangesCard messageId="m1" messageToolEvents={events} />
                    </CanvasThreadNodeIndexProvider>
                </CanvasAssistantApiContext.Provider>
            </AntdApp>,
        );

        expect(screen.getByText("本轮画布变更")).toBeTruthy();
        expect(screen.queryByText(/5 个节点/)).toBeNull();
        expect(screen.queryByText("分镜 5")).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "展开其余 1 个节点" }));
        expect(screen.getByText("分镜 5")).toBeTruthy();
    });
});
