// @vitest-environment jsdom
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { buildCanvasConnectionPathD } from "@/features/canvas/lib/canvas-connection-geometry";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { reuseStableMapValues, sameBatchMotion, sameMentionReferences } from "@/features/canvas/lib/canvas-render-memo";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { useCanvasGenerationStore, useIsCanvasNodeRunning } from "../[id]/hooks/use-canvas-generation-store";
import { LoadingContent } from "./canvas-node-media-content";

const renderCounts = vi.hoisted(() => new Map<string, number>());
const receivedProps = vi.hoisted(
    () =>
        new Map<
            string,
            {
                mentionReferences: unknown;
                panelWidth?: number;
                mediaActive?: boolean;
                onMediaPlayRequest?: (nodeId: string) => void;
                onMediaDeactivate?: (nodeId: string) => void;
            }
        >(),
);

type MockCanvasNodeProps = {
    data: CanvasNodeData;
    showPanel?: boolean;
    panelWidth?: number;
    renderPanel?: (node: CanvasNodeData) => React.ReactNode;
    renderNodeContent?: (node: CanvasNodeData) => React.ReactNode;
    mentionReferences?: unknown;
    mediaActive?: boolean;
    onMediaPlayRequest?: (nodeId: string) => void;
    onMediaDeactivate?: (nodeId: string) => void;
    isSelected?: boolean;
    isRelated?: boolean;
    isFocusRelated?: boolean;
    isConnectionTarget?: boolean;
    isConnecting?: boolean;
    renderLOD?: string;
    scale?: number;
    readOnly?: boolean;
    batchCount?: number;
    groupChildCount?: number;
    isGroupDropTarget?: boolean;
    batchExpanded?: boolean;
    batchClosing?: boolean;
    batchOpening?: boolean;
    batchRecovering?: boolean;
    batchMotion?: { x: number; y: number; index: number };
};

function mockUsesCustomContent(type: CanvasNodeType) {
    return type === CanvasNodeType.Config || type === CanvasNodeType.Director;
}

function areMockCanvasNodePropsEqual(prev: MockCanvasNodeProps, next: MockCanvasNodeProps) {
    return (
        prev.data === next.data &&
        prev.scale === next.scale &&
        prev.renderLOD === next.renderLOD &&
        prev.mediaActive === next.mediaActive &&
        prev.onMediaPlayRequest === next.onMediaPlayRequest &&
        prev.onMediaDeactivate === next.onMediaDeactivate &&
        prev.isSelected === next.isSelected &&
        prev.isRelated === next.isRelated &&
        prev.isFocusRelated === next.isFocusRelated &&
        prev.isConnectionTarget === next.isConnectionTarget &&
        prev.isConnecting === next.isConnecting &&
        prev.showPanel === next.showPanel &&
        (prev.panelWidth === next.panelWidth || (!prev.showPanel && !next.showPanel)) &&
        prev.readOnly === next.readOnly &&
        prev.mentionReferences === next.mentionReferences &&
        prev.batchCount === next.batchCount &&
        prev.groupChildCount === next.groupChildCount &&
        prev.isGroupDropTarget === next.isGroupDropTarget &&
        prev.batchExpanded === next.batchExpanded &&
        prev.batchClosing === next.batchClosing &&
        prev.batchOpening === next.batchOpening &&
        prev.batchRecovering === next.batchRecovering &&
        prev.batchMotion?.x === next.batchMotion?.x &&
        prev.batchMotion?.y === next.batchMotion?.y &&
        prev.batchMotion?.index === next.batchMotion?.index &&
        // 精确镜像真实 CanvasNode.areCanvasNodePropsEqual 短路语义：未开面板的普通节点跳过 renderPanel/renderNodeContent 引用变更。
        (prev.renderPanel === next.renderPanel || (!prev.showPanel && !next.showPanel)) &&
        (prev.renderNodeContent === next.renderNodeContent || !mockUsesCustomContent(next.data.type))
    );
}

vi.mock("./canvas-node", () => ({
    CanvasNode: React.memo(function MockCanvasNode(props: MockCanvasNodeProps) {
        renderCounts.set(props.data.id, (renderCounts.get(props.data.id) || 0) + 1);
        receivedProps.set(props.data.id, {
            mentionReferences: props.mentionReferences,
            panelWidth: props.panelWidth,
            mediaActive: props.mediaActive,
            onMediaPlayRequest: props.onMediaPlayRequest,
            onMediaDeactivate: props.onMediaDeactivate,
        });
        return (
            <div
                data-testid={`node-${props.data.id}`}
                data-node-id={props.data.id}
                data-node-type={props.data.type}
                data-media-active={props.mediaActive ? "true" : "false"}
            >
                {props.data.type === CanvasNodeType.Group ? (
                    <div data-group-header data-testid={`group-header-${props.data.id}`}>
                        {props.data.title}
                    </div>
                ) : null}
                {props.data.metadata?.status === "loading" ? (
                    <LoadingContent node={props.data} theme={canvasThemes.dark} />
                ) : mockUsesCustomContent(props.data.type) ? (
                    props.renderNodeContent?.(props.data)
                ) : (
                    props.data.title
                )}
                {props.showPanel ? <div data-testid={`panel-${props.data.id}`}>{props.renderPanel?.(props.data)}</div> : null}
            </div>
        );
    }, areMockCanvasNodePropsEqual),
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
            metadata: { status: "loading", startedAt: Date.now() },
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

        // 推进 5 秒：只有 LoadingContent 内部计时更新，CanvasNode 本身不重渲染。
        act(() => {
            vi.advanceTimersByTime(5_000);
        });
        expect(screen.getByText("5秒")).toBeInTheDocument();
        expect(renderCounts.get("n-loading")).toBe(1);
        expect(renderCounts.get("n-static")).toBe(1);

        // 模拟无关属性（如 viewportScale 不变但仅改变 dialogNodeId 指向 loadingNode）触发 CanvasWorldLayers 重渲染：
        // 静止节点收到的 mentionReferences（模块级空数组）引用不变，React.memo 命中零重渲染！
        rerender(<CanvasWorldLayers {...baseProps} dialogNodeId="n-loading" panelWidth={300} />);
        expect(renderCounts.get("n-static")).toBe(1);
        expect(receivedProps.get("n-static")!.mentionReferences).toBe(firstRefs);
        expect(receivedProps.get("n-loading")!.panelWidth).toBe(300);
        expect(receivedProps.get("n-static")!.panelWidth).toBeUndefined();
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

    it("主画布视频单实例激活槽位互斥切换，且节点删除或归入折叠组后自动重置", () => {
        const groupNode = makeNode("group-1", { type: CanvasNodeType.Group, metadata: { collapsed: false } });
        const videoA = makeNode("v-a", { type: CanvasNodeType.Video, metadata: { groupId: "group-1" } });
        const videoB = makeNode("v-b", { type: CanvasNodeType.Video });
        const nodes = [groupNode, videoA, videoB];
        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();

        const buildProps = (list: CanvasNodeData[]) => ({
            nodes: list,
            visibleNodes: list,
            visibleNodeIds: new Set(list.map((n) => n.id)),
            visibleConnections: [],
            nodeById: new Map(list.map((n) => [n.id, n])),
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
            onViewImage: noop,
            onOpenMediaVersions: noop,
            onOpenTextEditor: noop,
            onSelectReference: noop,
            onNodeContextMenu: noop,
        });

        const { rerender } = render(<CanvasWorldLayers {...buildProps(nodes)} />);
        expect(screen.getByTestId("node-v-a")).toHaveAttribute("data-media-active", "false");
        expect(screen.getByTestId("node-v-b")).toHaveAttribute("data-media-active", "false");

        // 激活 v-a：只有 v-a 激活，且回调引用稳定
        act(() => {
            receivedProps.get("v-a")!.onMediaPlayRequest!("v-a");
        });
        expect(screen.getByTestId("node-v-a")).toHaveAttribute("data-media-active", "true");
        expect(screen.getByTestId("node-v-b")).toHaveAttribute("data-media-active", "false");

        // 切到 v-b：v-a 自动失活，v-b 成为唯一激活视频
        act(() => {
            receivedProps.get("v-b")!.onMediaPlayRequest!("v-b");
        });
        expect(screen.getByTestId("node-v-a")).toHaveAttribute("data-media-active", "false");
        expect(screen.getByTestId("node-v-b")).toHaveAttribute("data-media-active", "true");

        // 删除 v-b 后再切回 v-a 并折叠其所属分组：激活态自动归零
        rerender(<CanvasWorldLayers {...buildProps([groupNode, videoA])} />);
        act(() => {
            receivedProps.get("v-a")!.onMediaPlayRequest!("v-a");
        });
        expect(screen.getByTestId("node-v-a")).toHaveAttribute("data-media-active", "true");

        const collapsedGroup = makeNode("group-1", { type: CanvasNodeType.Group, metadata: { collapsed: true } });
        rerender(<CanvasWorldLayers {...buildProps([collapsedGroup, videoA])} />);
        // 展开分组后，v-a 保持已归零的未激活态
        rerender(<CanvasWorldLayers {...buildProps([groupNode, videoA])} />);
        expect(screen.getByTestId("node-v-a")).toHaveAttribute("data-media-active", "false");
    });

    it("50 节点画布中仅 1 个节点更新进度时，配合结构保引用其余 49 个节点零重渲染", () => {
        const initialNodes = Array.from({ length: 50 }, (_, index) =>
            makeNode(`n-${index}`, {
                position: { x: index * 400, y: 0 },
                metadata: { status: index === 0 ? "loading" : "success" },
            }),
        );
        const buildMentionMap = (list: CanvasNodeData[]) =>
            new Map<string, CanvasResourceReference[]>(
                list.map((node) => [
                    node.id,
                    [{ id: `ref-${node.id}`, nodeId: node.id, kind: "image", label: node.title, title: node.title, active: true }],
                ]),
            );
        const buildMotionMap = (list: CanvasNodeData[]) =>
            new Map(list.map((node, index) => [node.id, { x: 10, y: 20, index }]));

        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();

        const firstMentions = reuseStableMapValues<string, CanvasResourceReference[]>(
            buildMentionMap(initialNodes),
            new Map<string, CanvasResourceReference[]>(),
            sameMentionReferences,
        );
        const firstMotion = reuseStableMapValues<string, { x: number; y: number; index: number }>(
            buildMotionMap(initialNodes),
            new Map<string, { x: number; y: number; index: number }>(),
            sameBatchMotion,
        );

        const buildProps = (
            list: CanvasNodeData[],
            mentions: Map<string, CanvasResourceReference[]>,
            motions: Map<string, { x: number; y: number; index: number }>,
        ) => ({
            nodes: list,
            visibleNodes: list,
            visibleNodeIds: new Set(list.map((n) => n.id)),
            visibleConnections: [],
            nodeById: new Map(list.map((n) => [n.id, n])),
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
            batchMotionById: motions,
            showImageInfo: false,
            mentionReferencesByNodeId: mentions,
            nodeDragging: false,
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
            onViewImage: noop,
            onOpenMediaVersions: noop,
            onOpenTextEditor: noop,
            onSelectReference: noop,
            onNodeContextMenu: noop,
        });

        const { rerender } = render(<CanvasWorldLayers {...buildProps(initialNodes, firstMentions, firstMotion)} />);
        for (let i = 0; i < 50; i += 1) {
            expect(renderCounts.get(`n-${i}`)).toBe(1);
        }

        // 仅更新节点 0 的持久化状态，其余 49 个节点保持对象引用不变；重新构造 Map 后经 reuseStableMapValues 稳定引用
        const nextNodes = initialNodes.map((node, index) =>
            index === 0 ? { ...node, metadata: { ...node.metadata, status: "success" as const } } : node,
        );
        const nextMentions = reuseStableMapValues(buildMentionMap(nextNodes), firstMentions, sameMentionReferences);
        const nextMotion = reuseStableMapValues(buildMotionMap(nextNodes), firstMotion, sameBatchMotion);

        rerender(<CanvasWorldLayers {...buildProps(nextNodes, nextMentions, nextMotion)} />);

        expect(renderCounts.get("n-0")).toBe(2);
        for (let i = 1; i < 50; i += 1) {
            expect(renderCounts.get(`n-${i}`)).toBe(1);
        }
    });

    it("透传 connectionStyle、reconnectingConnectionId、onReconnectStart 与 readOnly 到连线层", () => {
        const nodeA = makeNode("a", { position: { x: 0, y: 0 }, width: 200, height: 100 });
        const nodeB = makeNode("b", { position: { x: 400, y: 200 }, width: 200, height: 100 });
        const nodes = [nodeA, nodeB];
        const connections: CanvasConnection[] = [{ id: "edge-1", fromNodeId: "a", toNodeId: "b" }];
        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();
        const onReconnectStart = vi.fn();

        const baseProps = {
            projectId: "proj-conn",
            nodes,
            visibleNodes: nodes,
            visibleNodeIds: new Set(["a", "b"]),
            visibleConnections: connections,
            nodeById: new Map(nodes.map((n) => [n.id, n])),
            nodeRenderLODById: emptyMap,
            viewportScale: 1,
            selectedNodeIds: emptySet,
            relatedNodeIds: emptySet,
            relatedConnectionIds: emptySet,
            activeNodeId: null,
            selectedConnectionId: "edge-1",
            connectionStyle: "step" as const,
            reconnectingConnectionId: null as string | null,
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
            renderPanel: () => null,
            renderNodeContent: () => null,
            onSelectConnection: noop,
            onConnectionContextMenu: noop,
            onReconnectStart,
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
            onViewImage: noop,
            onOpenMediaVersions: noop,
            onOpenTextEditor: noop,
            onSelectReference: noop,
            onNodeContextMenu: noop,
        };

        const { container, rerender } = render(<CanvasWorldLayers {...baseProps} />);
        const hitPath = container.querySelector('path[data-connection-id="edge-1"]');
        expect(hitPath?.getAttribute("d")).toBe(buildCanvasConnectionPathD(200, 50, 400, 250, "step"));

        const targetHandle = container.querySelector('[data-connection-reconnect-handle="target"]');
        expect(targetHandle).not.toBeNull();
        fireEvent.pointerDown(targetHandle!);
        expect(onReconnectStart).toHaveBeenCalledTimes(1);
        expect(onReconnectStart.mock.calls[0]?.[1]).toEqual(connections[0]);
        expect(onReconnectStart.mock.calls[0]?.[2]).toBe("target");

        // 重连中：隐藏重连手柄，渲染虚线提示
        rerender(<CanvasWorldLayers {...baseProps} reconnectingConnectionId="edge-1" />);
        expect(container.querySelector('[data-connection-reconnecting="true"]')).not.toBeNull();
        expect(container.querySelector("[data-connection-reconnect-handle]")).toBeNull();

        // 只读态：即使选中也不渲染重连手柄
        rerender(<CanvasWorldLayers {...baseProps} readOnly />);
        expect(container.querySelector("[data-connection-reconnect-handle]")).toBeNull();
    });

    it("常态无选中/无悬停时 0 条普通连线 SVG DOM 挂载，悬停或选中后按需挂载流光与重连手柄且 50 节点不陪跑", () => {
        const nodes = Array.from({ length: 50 }, (_, index) =>
            makeNode(`n-${index}`, { position: { x: index * 360, y: 0 }, width: 200, height: 100 }),
        );
        const connections: CanvasConnection[] = [
            { id: "edge-0", fromNodeId: "n-0", toNodeId: "n-1" },
            { id: "edge-1", fromNodeId: "n-1", toNodeId: "n-2" },
            { id: "edge-2", fromNodeId: "n-2", toNodeId: "n-3" },
        ];
        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();
        const hitTestConnection = vi.fn((clientX: number, clientY: number) =>
            clientX >= 200 && clientX <= 360 && Math.abs(clientY - 50) <= 8 ? "edge-0" : null,
        );
        const containerRef: React.RefObject<HTMLDivElement | null> = { current: null };

        function Harness({
            selectedConnectionId = null,
            relatedConnectionIds = emptySet,
            nodeDragging = false,
        }: {
            selectedConnectionId?: string | null;
            relatedConnectionIds?: ReadonlySet<string>;
            nodeDragging?: boolean;
        }) {
            return (
                <div ref={containerRef} data-testid="stage-container">
                    <CanvasWorldLayers
                        projectId="proj-active-svg"
                        containerRef={containerRef}
                        nodes={nodes}
                        visibleNodes={nodes}
                        visibleNodeIds={new Set(nodes.map((n) => n.id))}
                        visibleConnections={connections}
                        nodeById={new Map(nodes.map((n) => [n.id, n]))}
                        nodeRenderLODById={emptyMap}
                        viewportScale={1}
                        selectedNodeIds={emptySet}
                        relatedNodeIds={emptySet}
                        relatedConnectionIds={relatedConnectionIds}
                        activeNodeId={null}
                        selectedConnectionId={selectedConnectionId}
                        hitTestConnection={hitTestConnection}
                        connectionStyle="straight"
                        reconnectingConnectionId={null}
                        connectionTargetNodeId={null}
                        connectionApproach={null}
                        nodeStackOrder={[]}
                        connectingParams={null}
                        referencePickerNodeId={null}
                        referenceConnectedNodeIds={emptySet}
                        dialogNodeId={null}
                        selectionBoxActive={false}
                        batchChildCountById={emptyMap}
                        groupChildCountById={emptyMap}
                        dropTargetGroupId={null}
                        collapsingBatchIds={emptySet}
                        openingBatchIds={emptySet}
                        batchMotionById={emptyMap}
                        showImageInfo={false}
                        mentionReferencesByNodeId={emptyMap}
                        nodeDragging={nodeDragging}
                        renderPanel={() => null}
                        renderNodeContent={() => null}
                        onSelectConnection={noop}
                        onConnectionContextMenu={noop}
                        onReconnectStart={noop}
                        onNodeMouseDown={noop}
                        onNodeHoverStart={noop}
                        onNodeHoverEnd={noop}
                        onConnectStart={noop}
                        onNodeResize={noop}
                        onNodeContentChange={noop}
                        onNodeTitleChange={noop}
                        onToggleBatch={noop}
                        onSetBatchPrimary={noop}
                        onRetryNode={noop}
                        onUploadNode={noop}
                        onViewImage={noop}
                        onOpenMediaVersions={noop}
                        onOpenTextEditor={noop}
                        onSelectReference={noop}
                        onNodeContextMenu={noop}
                    />
                </div>
            );
        }

        const { container, rerender } = render(<Harness />);
        // 1. 常态下：尽管画布存在 3 条可见连线，SVG 中 0 条连线 <path> DOM 挂载
        expect(container.querySelectorAll("svg path[data-connection-id]").length).toBe(0);
        expect(container.querySelector("[data-connection-beam]")).toBeNull();
        expect(container.querySelector("[data-connection-reconnect-handle]")).toBeNull();
        expect(renderCounts.get("n-10")).toBe(1);

        // 2. 指针悬停命中 edge-0（rAF 节流后触发）：仅挂载 edge-0 的流光与重连手柄，并标出容器 pointer 手型，50 个节点零陪跑重渲染
        const stageContainer = screen.getByTestId("stage-container");
        fireEvent.pointerMove(stageContainer, { clientX: 280, clientY: 50, buttons: 0 });
        act(() => {
            vi.advanceTimersByTime(32);
        });
        expect(hitTestConnection).toHaveBeenCalledWith(280, 50);
        expect(container.querySelectorAll('svg path[data-connection-id="edge-0"]').length).toBeGreaterThan(0);
        expect(container.querySelector('svg path[data-connection-id="edge-1"]')).toBeNull();
        expect(container.querySelector("[data-connection-beam]")).not.toBeNull();
        expect(container.querySelectorAll("[data-connection-reconnect-handle]").length).toBe(2);
        expect(stageContainer.dataset.canvasConnectionHover).toBe("true");
        // 悬停连线只更新 CanvasWorldLayers 内部 SVG 覆盖层，50 个节点全部零陪跑重渲染！
        for (let i = 0; i < 50; i += 1) {
            expect(renderCounts.get(`n-${i}`)).toBe(1);
        }

        // 3. 指针移至重连手柄上时保持悬停边挂载，不卸载重连手柄
        const sourceHandle = container.querySelector('[data-connection-reconnect-handle="source"]')!;
        fireEvent.pointerMove(sourceHandle, { clientX: 200, clientY: 50, buttons: 0 });
        expect(container.querySelectorAll("[data-connection-reconnect-handle]").length).toBe(2);

        // 4. 指针移离容器后立即卸载回 0 条连线 DOM 并清掉手型标记
        fireEvent.pointerLeave(stageContainer);
        expect(container.querySelectorAll("svg path[data-connection-id]").length).toBe(0);
        expect(stageContainer.dataset.canvasConnectionHover).toBeUndefined();

        // 5. 选中节点关联边（relatedConnectionIds）仅渲染关联子集，其余普通边不挂载
        rerender(<Harness relatedConnectionIds={new Set(["edge-2"])} />);
        expect(container.querySelectorAll('svg path[data-connection-id="edge-2"]').length).toBeGreaterThan(0);
        expect(container.querySelector('svg path[data-connection-id="edge-0"]')).toBeNull();
        expect(container.querySelector('svg path[data-connection-id="edge-1"]')).toBeNull();
    });

    it("50 节点画布中未开面板的 49 个普通节点依然 0 重渲染，同时打开面板的节点与 Config 节点在 renderPanel/renderNodeContent 更新时必刷新", () => {
        const regularNodes = Array.from({ length: 49 }, (_, index) =>
            makeNode(`n-${index}`, { position: { x: index * 320, y: 0 } }),
        );
        const configNode = makeNode("cfg-1", {
            type: CanvasNodeType.Config,
            position: { x: 0, y: 300 },
        });
        const nodes = [...regularNodes, configNode];
        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();

        const buildProps = (
            dialogNodeId: string | null,
            renderPanel: (node: CanvasNodeData) => React.ReactNode,
            renderNodeContent: (node: CanvasNodeData) => React.ReactNode,
        ) => ({
            projectId: "proj-panel-passthrough",
            nodes,
            visibleNodes: nodes,
            visibleNodeIds: new Set(nodes.map((n) => n.id)),
            visibleConnections: [],
            nodeById: new Map(nodes.map((n) => [n.id, n])),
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
            dialogNodeId,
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
            renderPanel,
            renderNodeContent,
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
            onViewImage: noop,
            onOpenMediaVersions: noop,
            onOpenTextEditor: noop,
            onSelectReference: noop,
            onNodeContextMenu: noop,
        });

        // 场景 A：50 节点中打开 n-0 面板，且上游变更产生新的 renderPanel / renderNodeContent 闭包
        const { rerender } = render(
            <CanvasWorldLayers
                {...buildProps(
                    "n-0",
                    (node) => <span>{`panel-v1:${node.id}`}</span>,
                    (node) => <span>{`config-v1:${node.id}`}</span>,
                )}
            />,
        );
        expect(screen.getByText("panel-v1:n-0")).toBeInTheDocument();
        expect(screen.getByText("config-v1:cfg-1")).toBeInTheDocument();
        for (let i = 0; i < 49; i += 1) expect(renderCounts.get(`n-${i}`)).toBe(1);
        expect(renderCounts.get("cfg-1")).toBe(1);

        rerender(
            <CanvasWorldLayers
                {...buildProps(
                    "n-0",
                    (node) => <span>{`panel-v2:${node.id}`}</span>,
                    (node) => <span>{`config-v2:${node.id}`}</span>,
                )}
            />,
        );

        // 打开面板的 n-0 与 Config 节点 cfg-1 必刷新并渲染最新闭包内容；其余未开面板的 48 个普通节点零重渲染！
        expect(screen.getByText("panel-v2:n-0")).toBeInTheDocument();
        expect(screen.getByText("config-v2:cfg-1")).toBeInTheDocument();
        expect(renderCounts.get("n-0")).toBe(2);
        expect(renderCounts.get("cfg-1")).toBe(2);
        for (let i = 1; i < 49; i += 1) {
            expect(renderCounts.get(`n-${i}`)).toBe(1);
        }

        // 场景 B：仅 49 个未开面板普通节点 + 1 个 Config 节点（全未开面板）更新 renderPanel 时，49 个普通节点全部 0 重渲染
        renderCounts.clear();
        const plain50 = Array.from({ length: 50 }, (_, index) =>
            makeNode(`p-${index}`, { position: { x: index * 320, y: 0 } }),
        );
        const plainProps = (dialogNodeId: string | null, label: string) => ({
            ...buildProps(dialogNodeId, () => <span>{label}</span>, () => null),
            nodes: plain50,
            visibleNodes: plain50,
            visibleNodeIds: new Set(plain50.map((n) => n.id)),
            nodeById: new Map(plain50.map((n) => [n.id, n])),
        });
        rerender(<CanvasWorldLayers {...plainProps("p-0", "p-v1")} />);
        expect(screen.getByText("p-v1")).toBeInTheDocument();
        rerender(<CanvasWorldLayers {...plainProps("p-0", "p-v2")} />);
        expect(screen.getByText("p-v2")).toBeInTheDocument();
        expect(renderCounts.get("p-0")).toBe(2);
        for (let i = 1; i < 50; i += 1) {
            expect(renderCounts.get(`p-${i}`)).toBe(1);
        }
    });

    it("Group 空白背板放行组内/穿组连线悬停命中，同时屏蔽 Group 标题栏与普通节点交互", () => {
        const group = makeNode("g-1", { type: CanvasNodeType.Group, position: { x: 0, y: 0 }, width: 800, height: 400 });
        const nodeA = makeNode("a", { position: { x: 40, y: 120 }, width: 160, height: 100, metadata: { groupId: "g-1" } });
        const nodeB = makeNode("b", { position: { x: 420, y: 120 }, width: 160, height: 100, metadata: { groupId: "g-1" } });
        const nodes = [group, nodeA, nodeB];
        const connections: CanvasConnection[] = [{ id: "edge-in-group", fromNodeId: "a", toNodeId: "b" }];
        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();
        const hitTestConnection = vi.fn(() => "edge-in-group");
        const containerRef: React.RefObject<HTMLDivElement | null> = { current: null };

        const { container } = render(
            <div ref={containerRef} data-testid="group-stage">
                <CanvasWorldLayers
                    projectId="proj-group-hit"
                    containerRef={containerRef}
                    nodes={nodes}
                    visibleNodes={nodes}
                    visibleNodeIds={new Set(nodes.map((n) => n.id))}
                    visibleConnections={connections}
                    nodeById={new Map(nodes.map((n) => [n.id, n]))}
                    nodeRenderLODById={emptyMap}
                    viewportScale={1}
                    selectedNodeIds={emptySet}
                    relatedNodeIds={emptySet}
                    relatedConnectionIds={emptySet}
                    activeNodeId={null}
                    selectedConnectionId={null}
                    hitTestConnection={hitTestConnection}
                    connectionStyle="straight"
                    reconnectingConnectionId={null}
                    connectionTargetNodeId={null}
                    connectionApproach={null}
                    nodeStackOrder={[]}
                    connectingParams={null}
                    referencePickerNodeId={null}
                    referenceConnectedNodeIds={emptySet}
                    dialogNodeId={null}
                    selectionBoxActive={false}
                    batchChildCountById={emptyMap}
                    groupChildCountById={new Map([["g-1", 2]])}
                    dropTargetGroupId={null}
                    collapsingBatchIds={emptySet}
                    openingBatchIds={emptySet}
                    batchMotionById={emptyMap}
                    showImageInfo={false}
                    mentionReferencesByNodeId={emptyMap}
                    nodeDragging={false}
                    renderPanel={() => null}
                    renderNodeContent={() => null}
                    onSelectConnection={noop}
                    onConnectionContextMenu={noop}
                    onReconnectStart={noop}
                    onNodeMouseDown={noop}
                    onNodeHoverStart={noop}
                    onNodeHoverEnd={noop}
                    onConnectStart={noop}
                    onNodeResize={noop}
                    onNodeContentChange={noop}
                    onNodeTitleChange={noop}
                    onToggleBatch={noop}
                    onSetBatchPrimary={noop}
                    onRetryNode={noop}
                    onUploadNode={noop}
                    onViewImage={noop}
                    onOpenMediaVersions={noop}
                    onOpenTextEditor={noop}
                    onSelectReference={noop}
                    onNodeContextMenu={noop}
                />
            </div>,
        );

        // 1. 指针在 Group 空白背板上移动：放行命中组内连线 edge-in-group
        fireEvent.pointerMove(screen.getByTestId("node-g-1"), { clientX: 300, clientY: 170, buttons: 0 });
        act(() => {
            vi.advanceTimersByTime(32);
        });
        expect(hitTestConnection).toHaveBeenCalledTimes(1);
        expect(container.querySelector('svg path[data-connection-id="edge-in-group"]')).not.toBeNull();

        // 2. 指针移入 Group 标题栏（data-group-header）：立即屏蔽连线命中，不抢标题栏交互
        fireEvent.pointerMove(screen.getByTestId("group-header-g-1"), { clientX: 120, clientY: 20, buttons: 0 });
        act(() => {
            vi.advanceTimersByTime(32);
        });
        expect(hitTestConnection).toHaveBeenCalledTimes(1);
        expect(container.querySelector('svg path[data-connection-id="edge-in-group"]')).toBeNull();

        // 3. 指针移入普通节点（data-node-type="image"）：同样屏蔽连线命中
        fireEvent.pointerMove(screen.getByTestId("node-a"), { clientX: 100, clientY: 150, buttons: 0 });
        act(() => {
            vi.advanceTimersByTime(32);
        });
        expect(hitTestConnection).toHaveBeenCalledTimes(1);
        expect(container.querySelector('svg path[data-connection-id="edge-in-group"]')).toBeNull();
    });

    it("打开全屏预览（fullscreenPreviewOpen=true）时立即卸载主画布 activeVideoNodeId，维持单解码器红线", () => {
        const videoA = makeNode("v-full-1", { type: CanvasNodeType.Video });
        const nodes = [videoA];
        const emptyMap = new Map();
        const emptySet = new Set<string>();
        const noop = vi.fn();

        const buildProps = (fullscreenPreviewOpen: boolean) => ({
            nodes,
            visibleNodes: nodes,
            visibleNodeIds: new Set(["v-full-1"]),
            visibleConnections: [],
            nodeById: new Map([["v-full-1", videoA]]),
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
            fullscreenPreviewOpen,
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
            onViewImage: noop,
            onOpenMediaVersions: noop,
            onOpenTextEditor: noop,
            onSelectReference: noop,
            onNodeContextMenu: noop,
        });

        const { rerender } = render(<CanvasWorldLayers {...buildProps(false)} />);
        act(() => {
            receivedProps.get("v-full-1")!.onMediaPlayRequest!("v-full-1");
        });
        expect(screen.getByTestId("node-v-full-1")).toHaveAttribute("data-media-active", "true");

        rerender(<CanvasWorldLayers {...buildProps(true)} />);
        expect(screen.getByTestId("node-v-full-1")).toHaveAttribute("data-media-active", "false");

        // 关闭全屏预览后主画布保持已释放态，不会无故复活后台解码器
        rerender(<CanvasWorldLayers {...buildProps(false)} />);
        expect(screen.getByTestId("node-v-full-1")).toHaveAttribute("data-media-active", "false");
    });
});
