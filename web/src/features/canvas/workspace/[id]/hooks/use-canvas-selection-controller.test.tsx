// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import type { PointerEvent as ReactPointerEvent } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { InteractionCoordinator } from "@/features/canvas/interaction/coordinator";
import { buildCanvasSpatialIndex, canvasNodeBounds, type CanvasSpatialIndex } from "@/features/canvas/lib/canvas-spatial-index";
import * as canvasRealtime from "@/features/canvas/services/canvas-realtime";
import { subscribeCanvasAlignmentGuides, subscribeCanvasNodeDragPreview, type CanvasNodeDragPreview } from "@/features/canvas/viewport/live";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasAlignmentOverlay } from "../../utils/canvas-alignment";
import { useCanvasSelectionController } from "./use-canvas-selection-controller";

function makeNode(
    id: string,
    type = CanvasNodeType.Image,
    metadata: CanvasNodeData["metadata"] = {},
    overrides: Partial<CanvasNodeData> = {},
): CanvasNodeData {
    return { id, type, title: id, position: { x: 100, y: 100 }, width: 200, height: 200, metadata, ...overrides };
}

function setupController(
    nodes: CanvasNodeData[],
    initialSelected: string[] = [],
    options?: { useSpatialIndex?: boolean; isDraftProject?: boolean },
) {
    const interaction = new InteractionCoordinator();
    const container = document.createElement("div");
    Object.defineProperty(container, "clientWidth", { value: 1200, configurable: true });
    Object.defineProperty(container, "clientHeight", { value: 800, configurable: true });
    const dragRef = { current: { isDraggingNode: false, hasMoved: false, startX: 0, startY: 0, initialSelectedNodes: [] as Array<{ id: string; x: number; y: number }>, clickedGroupId: null as string | null } };
    const nodesRef = { current: nodes };
    const selectedNodeIdsRef = { current: new Set(initialSelected) };
    const setDialogNodeId = vi.fn();
    const setSelectedNodeIds = vi.fn();
    const setNodes = vi.fn((updater: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
        nodesRef.current = typeof updater === "function" ? updater(nodesRef.current) : updater;
    });
    const spatialIndexRef: { current: CanvasSpatialIndex<string> | null } = {
        current: options?.useSpatialIndex
            ? buildCanvasSpatialIndex(nodes.map((node) => ({ id: node.id, bounds: canvasNodeBounds(node), value: node.id })))
            : null,
    };
    const nodeByIdRef: { current: ReadonlyMap<string, CanvasNodeData> | null } = {
        current: options?.useSpatialIndex ? new Map(nodes.map((node) => [node.id, node])) : null,
    };

    const { result, rerender } = renderHook(
        ({ isDraftProject }: { isDraftProject?: boolean }) => useCanvasSelectionController({
            interaction,
            projectId: "p1",
            isDraftProject,
            containerRef: { current: container },
            dragRef,
            alignmentContextRef: { current: null },
            rafRef: { current: null },
            nodeDraggingRef: { current: false },
            historyPausedRef: { current: false },
            viewportRef: { current: { x: 0, y: 0, k: 1 } },
            nodesRef,
            spatialIndexRef: options?.useSpatialIndex ? spatialIndexRef : undefined,
            nodeByIdRef: options?.useSpatialIndex ? nodeByIdRef : undefined,
            selectedNodeIdsRef,
            selectionBoxRef: { current: null },
            setNodes,
            setSelectedNodeIds,
            setSelectedConnectionId: vi.fn(),
            setContextMenu: vi.fn(),
            setHoveredNodeId: vi.fn(),
            setToolbarNodeId: vi.fn(),
            setDialogNodeId,
            setAgentReferenceNodeClick: vi.fn(),
            setIsNodeDragging: vi.fn(),
            setDropTargetGroupId: vi.fn(),
            setSelectionBox: vi.fn(),
            onDeselect: vi.fn(),
            onNodeBringToFront: vi.fn(),
            screenToCanvas: (x, y) => ({ x, y }),
        }),
        { initialProps: { isDraftProject: options?.isDraftProject } },
    );

    return { result, rerender, interaction, container, nodesRef, setNodes, setDialogNodeId, setSelectedNodeIds };
}

function pointerEvent(overrides: Partial<ReactPointerEvent<HTMLDivElement>> = {}) {
    const el = document.createElement("div");
    return {
        button: 0,
        isPrimary: true,
        pointerId: 1,
        clientX: 120,
        clientY: 120,
        altKey: false,
        shiftKey: false,
        metaKey: false,
        ctrlKey: false,
        target: el,
        currentTarget: el,
        stopPropagation: vi.fn(),
        preventDefault: vi.fn(),
        ...overrides,
    } as unknown as ReactPointerEvent<HTMLDivElement>;
}

describe("useCanvasSelectionController (W5-05 & W2-C1)", () => {
    beforeEach(() => {
        vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
            cb(16);
            return 1;
        });
        vi.spyOn(window, "cancelAnimationFrame").mockImplementation(() => undefined);
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    test("单击批量图片组根节点 isBatchRoot 时正常打开节点编辑面板", () => {
        const root = makeNode("batch-root", CanvasNodeType.Image, { isBatchRoot: true, batchChildIds: ["c1", "c2"] });
        const c1 = makeNode("c1", CanvasNodeType.Image, { batchRootId: "batch-root" });
        const c2 = makeNode("c2", CanvasNodeType.Image, { batchRootId: "batch-root" });
        const { result, interaction, setDialogNodeId } = setupController([root, c1, c2]);

        act(() => {
            result.current.handleNodeMouseDown(pointerEvent(), "batch-root");
            interaction.pointer("up", { pointerId: 1, x: 120, y: 120 });
        });
        expect(setDialogNodeId).toHaveBeenLastCalledWith("batch-root");
    });

    test("多选或点击锁定 Group 节点不误开节点编辑面板；单选普通锁定节点才打开", () => {
        const lockedImg = makeNode("locked-img", CanvasNodeType.Image, { locked: true });
        const lockedGroup = makeNode("locked-group", CanvasNodeType.Group, { locked: true });
        const other = makeNode("other-img", CanvasNodeType.Image);

        const multi = setupController([lockedImg, other], ["other-img"]);
        act(() => {
            multi.result.current.handleNodeMouseDown(pointerEvent({ shiftKey: true }), "locked-img");
        });
        expect(multi.setDialogNodeId).toHaveBeenLastCalledWith(null);

        const group = setupController([lockedGroup]);
        act(() => {
            group.result.current.handleNodeMouseDown(pointerEvent(), "locked-group");
        });
        expect(group.setDialogNodeId).toHaveBeenLastCalledWith(null);

        const single = setupController([lockedImg]);
        act(() => {
            single.result.current.handleNodeMouseDown(pointerEvent(), "locked-img");
        });
        expect(single.setDialogNodeId).toHaveBeenLastCalledWith("locked-img");
    });

    test("单击角色卡、商品卡及其他无底部生成面板节点（含锁定态）不打开底部生图面板", () => {
        for (const type of [
            CanvasNodeType.Character,
            CanvasNodeType.Product,
            CanvasNodeType.ColorGrade,
            CanvasNodeType.MediaConversion,
            CanvasNodeType.Director,
            CanvasNodeType.Group,
        ]) {
            const node = makeNode(`node-${type}`, type);
            const normal = setupController([node]);
            act(() => {
                normal.result.current.handleNodeMouseDown(pointerEvent(), node.id);
                normal.interaction.pointer("up", { pointerId: 1, x: 120, y: 120 });
            });
            expect(normal.setDialogNodeId).toHaveBeenLastCalledWith(null);

            const lockedNode = makeNode(`locked-${type}`, type, { locked: true });
            const locked = setupController([lockedNode]);
            act(() => {
                locked.result.current.handleNodeMouseDown(pointerEvent(), lockedNode.id);
            });
            expect(locked.setDialogNodeId).toHaveBeenLastCalledWith(null);
        }
    });

    test("setPointerCapture 抛错时容错降级，不卡死 InteractionCoordinator 租约", () => {
        const { result, interaction } = setupController([makeNode("n1")]);
        const target = document.createElement("div");
        target.setPointerCapture = vi.fn(() => {
            throw new DOMException("Invalid pointerId", "InvalidStateError");
        });
        target.hasPointerCapture = vi.fn(() => false);

        expect(() => {
            act(() => {
                result.current.startCanvasSelection(pointerEvent({ currentTarget: target, target }));
            });
        }).not.toThrow();
        expect(interaction.current?.kind).toBe("selection");
        act(() => {
            interaction.current?.cancel();
        });
        expect(interaction.current).toBeUndefined();
    });

    test("拖拽期间按 Alt 实时取消吸附与辅助线、松开恢复，且按 Alt 松手提交零回弹", () => {
        const moving = makeNode("m", CanvasNodeType.Text, {}, { position: { x: 0, y: 0 }, width: 100, height: 100 });
        const target = makeNode("t", CanvasNodeType.Text, {}, { position: { x: 200, y: 200 }, width: 100, height: 100 });
        const { result, interaction, container, nodesRef } = setupController([moving, target], [], { useSpatialIndex: true });

        const previews: Array<CanvasNodeDragPreview | null> = [];
        const overlays: Array<CanvasAlignmentOverlay | null> = [];
        const unsubPreview = subscribeCanvasNodeDragPreview(container, (p) => previews.push(p));
        const unsubGuides = subscribeCanvasAlignmentGuides(container, (o) => overlays.push(o));

        // 1. 拖动 moving 向右 104px（moving.right=204 距 target.left=200 差 4px <= 7px => 跨边吸附到 offset.x=100）
        act(() => {
            result.current.handleNodeMouseDown(pointerEvent({ clientX: 50, clientY: 50 }), "m");
            interaction.pointer("move", { pointerId: 1, x: 154, y: 50, altKey: false });
        });
        expect(previews.at(-1)?.x).toBe(100);
        expect(overlays.at(-1)?.lines.some((l) => l.orientation === "vertical" && l.position === 200)).toBe(true);

        // 2. 鼠标静止按住 Alt => 立即跳回未吸附 offset.x=104 且辅助线立刻清空
        act(() => {
            window.dispatchEvent(new KeyboardEvent("keydown", { key: "Alt" }));
        });
        expect(previews.at(-1)?.x).toBe(104);
        expect(overlays.at(-1)).toBeNull();

        // 3. 松开 Alt => 立即重新吸附到 offset.x=100 并恢复辅助线
        act(() => {
            window.dispatchEvent(new KeyboardEvent("keyup", { key: "Alt" }));
        });
        expect(previews.at(-1)?.x).toBe(100);
        expect(overlays.at(-1)?.lines.some((l) => l.position === 200)).toBe(true);

        // 4. 再次按住 Alt 并松手 => 提交未吸附 x=104（绝不回弹到 100），且辅助线清空
        act(() => {
            window.dispatchEvent(new KeyboardEvent("keydown", { key: "Alt" }));
            interaction.pointer("up", { pointerId: 1, x: 154, y: 50, altKey: true });
        });
        expect(nodesRef.current.find((n) => n.id === "m")?.position.x).toBe(104);
        expect(overlays.at(-1)).toBeNull();

        unsubPreview();
        unsubGuides();
    });

    test("拖拽折叠分组不触发幽灵吸附、隐藏子节点不污染对齐包围盒且同步平移", () => {
        const collapsedA = makeNode("ga", CanvasNodeType.Group, { collapsed: true }, { position: { x: 0, y: 0 }, width: 200, height: 56 });
        const hiddenChildA = makeNode("ca", CanvasNodeType.Text, { groupId: "ga" }, { position: { x: 20, y: 240 }, width: 100, height: 100 });
        const collapsedB = makeNode("gb", CanvasNodeType.Group, { collapsed: true }, { position: { x: 500, y: 600 }, width: 200, height: 56 });
        // 藏在 collapsedB 里的幽灵子节点，坐标 x=102，若被纳入 targets 会在 moving.x=100 时误吸附
        const ghostChildB = makeNode("cb", CanvasNodeType.Text, { groupId: "gb" }, { position: { x: 102, y: 200 }, width: 100, height: 100 });
        // 位于 y=342 的外部可见节点：如果 ga 的 movingBounds 被 hiddenChildA(bottom=340) 污染，就会在 dy=0 时触发幽灵垂直吸附
        const lowerVisible = makeNode("lv", CanvasNodeType.Text, {}, { position: { x: 400, y: 342 }, width: 100, height: 100 });

        const { result, interaction, container, nodesRef } = setupController([collapsedA, hiddenChildA, collapsedB, ghostChildB, lowerVisible]);
        const overlays: Array<CanvasAlignmentOverlay | null> = [];
        const unsubGuides = subscribeCanvasAlignmentGuides(container, (o) => overlays.push(o));

        // 拖动折叠组 ga 向右 100px、向下 0px：既不应吸附到 ghostChildB(x=102)，也不应因为 hiddenChildA(bottom=340) 吸附到 lowerVisible(top=342)
        act(() => {
            result.current.handleNodeMouseDown(pointerEvent({ clientX: 20, clientY: 20 }), "ga");
            interaction.pointer("move", { pointerId: 1, x: 120, y: 20, altKey: false });
            interaction.pointer("up", { pointerId: 1, x: 120, y: 20, altKey: false });
        });

        expect(nodesRef.current.find((n) => n.id === "ga")?.position).toEqual({ x: 100, y: 0 });
        // 折叠组隐藏子节点同步平移 100px，展开后相对位置绝不偏移
        expect(nodesRef.current.find((n) => n.id === "ca")?.position).toEqual({ x: 120, y: 240 });
        // 整个过程没有触发任何针对隐藏子节点的幽灵辅助线
        expect(overlays.every((o) => !o || o.lines.length === 0)).toBe(true);

        unsubGuides();
    });

    test("空白草稿态 (isDraftProject=true) 跳过 subscribeCanvasRealtime，物化后自动建立实时连接", () => {
        const unsubscribe = vi.fn();
        const subscribeSpy = vi.spyOn(canvasRealtime, "subscribeCanvasRealtime").mockReturnValue(unsubscribe);

        const { rerender } = setupController([], [], { isDraftProject: true });
        expect(subscribeSpy).not.toHaveBeenCalled();

        // 草稿物化为正式画布后立即建立订阅
        rerender({ isDraftProject: false });
        expect(subscribeSpy).toHaveBeenCalledTimes(1);
        expect(subscribeSpy).toHaveBeenCalledWith("p1", expect.any(Function));
    });
});
