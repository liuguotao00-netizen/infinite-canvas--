// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import type { PointerEvent as ReactPointerEvent } from "react";
import { describe, expect, test, vi } from "vitest";

import { InteractionCoordinator } from "@/features/canvas/interaction/coordinator";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { useCanvasSelectionController } from "./use-canvas-selection-controller";

function makeNode(id: string, type = CanvasNodeType.Image, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return { id, type, title: id, position: { x: 100, y: 100 }, width: 200, height: 200, metadata };
}

function setupController(nodes: CanvasNodeData[], initialSelected: string[] = []) {
    const interaction = new InteractionCoordinator();
    const container = document.createElement("div");
    const dragRef = { current: { isDraggingNode: false, hasMoved: false, startX: 0, startY: 0, initialSelectedNodes: [] as Array<{ id: string; x: number; y: number }>, clickedGroupId: null as string | null } };
    const nodesRef = { current: nodes };
    const selectedNodeIdsRef = { current: new Set(initialSelected) };
    const setDialogNodeId = vi.fn();
    const setSelectedNodeIds = vi.fn();

    const { result } = renderHook(() => useCanvasSelectionController({
        interaction,
        projectId: "p1",
        containerRef: { current: container },
        dragRef,
        alignmentContextRef: { current: null },
        rafRef: { current: null },
        nodeDraggingRef: { current: false },
        historyPausedRef: { current: false },
        viewportRef: { current: { x: 0, y: 0, k: 1 } },
        nodesRef,
        selectedNodeIdsRef,
        selectionBoxRef: { current: null },
        setNodes: vi.fn(),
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
    }));

    return { result, interaction, container, setDialogNodeId, setSelectedNodeIds };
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

describe("useCanvasSelectionController (W5-05)", () => {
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

        // 1. 多选态（已有 other 选中，Shift 点击锁定节点）不误开面板
        const multi = setupController([lockedImg, other], ["other-img"]);
        act(() => {
            multi.result.current.handleNodeMouseDown(pointerEvent({ shiftKey: true }), "locked-img");
        });
        expect(multi.setDialogNodeId).toHaveBeenLastCalledWith(null);

        // 2. 点击锁定 Group 节点不误开面板
        const group = setupController([lockedGroup]);
        act(() => {
            group.result.current.handleNodeMouseDown(pointerEvent(), "locked-group");
        });
        expect(group.setDialogNodeId).toHaveBeenLastCalledWith(null);

        // 3. 单击普通锁定图片节点打开面板
        const single = setupController([lockedImg]);
        act(() => {
            single.result.current.handleNodeMouseDown(pointerEvent(), "locked-img");
        });
        expect(single.setDialogNodeId).toHaveBeenLastCalledWith("locked-img");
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
});
