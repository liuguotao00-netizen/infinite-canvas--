// @vitest-environment jsdom
import React from "react";
import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useCanvasGenerationStore, useIsCanvasNodeRunning } from "../[id]/hooks/use-canvas-generation-store";
import { LoadingContent } from "./canvas-node-media-content";

const renderCounts = vi.hoisted(() => new Map<string, number>());
const receivedProps = vi.hoisted(() => new Map<string, { mentionReferences: unknown; onConvertDraft: unknown }>());

vi.mock("./canvas-node", () => ({
    CanvasNode: React.memo(function MockCanvasNode(props: { data: CanvasNodeData; mentionReferences?: unknown; onConvertDraft?: unknown }) {
        renderCounts.set(props.data.id, (renderCounts.get(props.data.id) || 0) + 1);
        receivedProps.set(props.data.id, {
            mentionReferences: props.mentionReferences,
            onConvertDraft: props.onConvertDraft,
        });
        return (
            <div data-testid={`node-${props.data.id}`}>
                {props.data.metadata?.status === "loading" ? (
                    <LoadingContent node={props.data} theme={canvasThemes.dark} />
                ) : (
                    props.data.title
                )}
            </div>
        );
    }),
}));

import { CanvasWorldLayers } from "./canvas-world-layers";

function makeNode(id: string, overrides?: Partial<CanvasNodeData>): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `节点-${id}`,
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: {},
        ...overrides,
    };
}

describe("CanvasWorldLayers React.memo 防击穿与按 nodeId 局部订阅 (HIGH-34)", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date("2026-01-01T00:00:00.000Z"));
        renderCounts.clear();
        receivedProps.clear();
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    it("1 个节点处于 loading 时共享 1 秒时钟只刷新该节点内部 LoadingContent，静止节点与 CanvasWorldLayers 零重渲染", () => {
        const loadingNode = makeNode("n-loading", {
            type: CanvasNodeType.Video,
            metadata: { status: "loading", progress: 25, startedAt: Date.now() },
        });
        const staticNode = makeNode("n-static", {
            type: CanvasNodeType.Video,
            metadata: { status: "success", videoDraft: true, videoDraftSourceTaskId: "task-1" },
        });
        const nodes = [loadingNode, staticNode];
        const visibleNodeIds = new Set(nodes.map((n) => n.id));
        const nodeById = new Map(nodes.map((n) => [n.id, n]));
        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();
        const canConvertDraft = (node: CanvasNodeData) => Boolean(node.metadata?.videoDraft);
        const onConvertDraft = vi.fn(async () => undefined);

        const baseProps = {
            nodes,
            visibleNodes: nodes,
            visibleNodeIds,
            visibleConnections: [],
            nodeById,
            nodeRenderLODById: emptyMap,
            viewportScale: 1,
            selectedNodeIds: emptySet,
            relatedNodeIds: emptySet,
            relatedConnectionIds: emptySet,
            activeNodeId: null,
            selectedConnectionId: null,
            connectionTargetNodeId: null,
            connectionApproach: null,
            nodeStackOrder: [],
            connectingParams: null,
            referencePickerNodeId: null,
            referenceConnectedNodeIds: emptySet,
            dialogNodeId: null,
            selectionBoxActive: false,
            batchChildCountById: emptyMap,
            groupChildCountById: emptyMap,
            dropTargetGroupId: null,
            collapsingBatchIds: emptySet,
            openingBatchIds: emptySet,
            batchMotionById: emptyMap,
            showImageInfo: false,
            mentionReferencesByNodeId: emptyMap,
            nodeDragging: false,
            convertingDraftTaskIds: emptySet,
            renderPanel: () => null,
            renderNodeContent: () => null,
            onSelectConnection: noop,
            onConnectionContextMenu: noop,
            onNodeMouseDown: noop,
            onNodeHoverStart: noop,
            onNodeHoverEnd: noop,
            onConnectStart: noop,
            onNodeResize: noop,
            onNodeContentChange: noop,
            onNodeTitleChange: noop,
            onToggleBatch: noop,
            onSetBatchPrimary: noop,
            onRetryNode: noop,
            onUploadNode: noop,
            canConvertDraft,
            onConvertDraft,
            onViewImage: noop,
            onOpenMediaVersions: noop,
            onOpenTextEditor: noop,
            onSelectReference: noop,
            onNodeContextMenu: noop,
        };

        const { rerender } = render(<CanvasWorldLayers {...baseProps} />);
        expect(renderCounts.get("n-loading")).toBe(1);
        expect(renderCounts.get("n-static")).toBe(1);

        const firstRefs = receivedProps.get("n-static")!.mentionReferences;
        const firstConvert = receivedProps.get("n-static")!.onConvertDraft;
        expect(typeof firstConvert).toBe("function");

        // 推进 5 秒：只有 LoadingContent 内部计时更新，CanvasNode 本身不重渲染。
        act(() => {
            vi.advanceTimersByTime(5_000);
        });
        expect(screen.getByText("5秒")).toBeInTheDocument();
        expect(renderCounts.get("n-loading")).toBe(1);
        expect(renderCounts.get("n-static")).toBe(1);

        // 模拟无关属性（如 viewportScale 不变但仅改变 dialogNodeId 指向 loadingNode）触发 CanvasWorldLayers 重渲染：
        // 静止节点收到的 mentionReferences（模块级空数组）与 onConvertDraft（稳定回调）引用不变，React.memo 命中零重渲染！
        rerender(<CanvasWorldLayers {...baseProps} dialogNodeId="n-loading" />);
        expect(renderCounts.get("n-static")).toBe(1);
        expect(receivedProps.get("n-static")!.mentionReferences).toBe(firstRefs);
        expect(receivedProps.get("n-static")!.onConvertDraft).toBe(firstConvert);
    });

    it("按 nodeId 局部订阅运行状态：切换节点 A 运行状态仅重渲染 A，节点 B 与宿主零重渲染", () => {
        let hostRenders = 0;
        let nodeARenders = 0;
        let nodeBRenders = 0;
        let setRunning!: (value: string | null) => void;

        function NodeBadge({ projectId, nodeId, onRender }: { projectId: string; nodeId: string; onRender: () => void }) {
            onRender();
            const running = useIsCanvasNodeRunning(projectId, nodeId);
            return <span data-testid={`running-${nodeId}`}>{running ? "running" : "idle"}</span>;
        }

        function Host() {
            hostRenders += 1;
            const store = useCanvasGenerationStore("proj-1");
            setRunning = store.setRunningNodeId;
            return (
                <>
                    <NodeBadge projectId="proj-1" nodeId="node-a" onRender={() => { nodeARenders += 1; }} />
                    <NodeBadge projectId="proj-1" nodeId="node-b" onRender={() => { nodeBRenders += 1; }} />
                </>
            );
        }

        render(<Host />);
        expect(hostRenders).toBe(1);
        expect(nodeARenders).toBe(1);
        expect(nodeBRenders).toBe(1);

        act(() => {
            setRunning("node-a");
        });
        expect(screen.getByTestId("running-node-a").textContent).toBe("running");
        expect(screen.getByTestId("running-node-b").textContent).toBe("idle");
        // 宿主与无关节点 B 零重渲染！
        expect(hostRenders).toBe(1);
        expect(nodeARenders).toBe(2);
        expect(nodeBRenders).toBe(1);

        act(() => {
            setRunning(null);
        });
        expect(screen.getByTestId("running-node-a").textContent).toBe("idle");
        expect(hostRenders).toBe(1);
        expect(nodeARenders).toBe(3);
        expect(nodeBRenders).toBe(1);
    });
});
