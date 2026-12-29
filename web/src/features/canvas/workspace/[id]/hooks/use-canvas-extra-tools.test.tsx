// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { useCanvasExtraTools } from "./use-canvas-extra-tools";
import { useCanvasUiStore } from "./use-canvas-ui-store";

function imageNode(id: string): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: id,
        position: { x: 0, y: 0 },
        width: 240,
        height: 240,
        metadata: { content: `https://cdn.example/${id}.png` },
    };
}

describe("useCanvasExtraTools Escape 优先级与 compareOpen 僵尸防护", () => {
    test("handleEscapePriority 按 compareOpen -> collageOpen -> searchOpen -> pickingReference(返回输入框) -> batchConnecting -> focusMode 依次退场", () => {
        const noop = vi.fn();
        const setSelectedNodeIds = vi.fn();
        const setDialogNodeId = vi.fn();
        const nodes = [imageNode("img-1"), imageNode("img-2")];
        const selected = new Set(["img-1", "img-2"]);

        const { result } = renderHook(() => {
            const ui = useCanvasUiStore();
            const extraTools = useCanvasExtraTools(
                {
                    message: { warning: noop, success: noop, error: noop, loading: () => noop } as never,
                    projectId: "p1",
                    effectiveConfig: {} as never,
                    nodes,
                    nodesRef: { current: nodes },
                    connectionsRef: { current: [] },
                    selectedNodeIds: selected,
                    selectedNodeIdsRef: { current: selected },
                    setConnections: noop,
                    setSelectedNodeIds,
                    setSelectedConnectionId: noop,
                    setDialogNodeId,
                    commitProjectPatch: noop,
                    batchConnectActive: ui.batchConnectActive,
                    setBatchConnectActive: ui.setBatchConnectActive,
                    referencePickerNodeId: ui.referencePickerNodeId,
                    interactionMode: ui.interactionMode,
                    cancelInteractionMode: ui.cancelInteractionMode,
                },
                {
                    getCanvasCenter: () => ({ x: 0, y: 0 }),
                    createImageFileNode: vi.fn(),
                },
            );
            return { ui, extraTools };
        });

        act(() => {
            result.current.extraTools.setFocusMode(true);
            result.current.ui.setReferencePickerNodeId("img-1");
            result.current.extraTools.setSearchOpen(true);
            result.current.extraTools.setCollageOpen(true);
            result.current.extraTools.setCompareOpen(true);
        });

        // 1. 优先关闭 compareOpen，不误伤 focusMode 或 pickingReference
        let handled = false;
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.extraTools.compareOpen).toBe(false);
        expect(result.current.extraTools.collageOpen).toBe(true);
        expect(result.current.extraTools.focusMode).toBe(true);
        expect(result.current.ui.interactionMode).toBe("pickingReference");

        // 2. 次优先关闭 collageOpen
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.extraTools.collageOpen).toBe(false);
        expect(result.current.extraTools.searchOpen).toBe(true);

        // 3. 关闭 searchOpen
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.extraTools.searchOpen).toBe(false);
        expect(result.current.ui.interactionMode).toBe("pickingReference");

        // 4. 退出 pickingReference 时同步恢复选中目标节点并重新打开输入框
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.ui.interactionMode).toBe("idle");
        expect(setSelectedNodeIds).toHaveBeenCalledWith(new Set(["img-1"]));
        expect(setDialogNodeId).toHaveBeenCalledWith("img-1");
        expect(result.current.extraTools.focusMode).toBe(true);

        // 5. 退出专注模式
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.extraTools.focusMode).toBe(false);

        // 6. 无高优先模态，返回 false 交由常规清选区逻辑
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(false);
    });

    test("有效选中图片数跌破 2 张时自动复位 compareOpen", () => {
        const noop = vi.fn();
        const nodes = [imageNode("img-1"), imageNode("img-2")];
        const selectedRef = { current: new Set(["img-1", "img-2"]) };

        const { result, rerender } = renderHook(
            ({ selected }: { selected: Set<string> }) => {
                selectedRef.current = selected;
                const ui = useCanvasUiStore();
                return useCanvasExtraTools(
                    {
                        message: { warning: noop, success: noop, error: noop, loading: () => noop } as never,
                        projectId: "p1",
                        effectiveConfig: {} as never,
                        nodes,
                        nodesRef: { current: nodes },
                        connectionsRef: { current: [] },
                        selectedNodeIds: selected,
                        selectedNodeIdsRef: selectedRef,
                        setConnections: noop,
                        setSelectedNodeIds: noop,
                        setSelectedConnectionId: noop,
                        commitProjectPatch: noop,
                        batchConnectActive: ui.batchConnectActive,
                        setBatchConnectActive: ui.setBatchConnectActive,
                        interactionMode: ui.interactionMode,
                        cancelInteractionMode: ui.cancelInteractionMode,
                    },
                    {
                        getCanvasCenter: () => ({ x: 0, y: 0 }),
                        createImageFileNode: vi.fn(),
                    },
                );
            },
            { initialProps: { selected: new Set(["img-1", "img-2"]) } },
        );

        act(() => {
            result.current.setCompareOpen(true);
        });
        expect(result.current.compareOpen).toBe(true);

        rerender({ selected: new Set(["img-1"]) });
        expect(result.current.compareOpen).toBe(false);
    });

    test("拼图弹窗提交期间 handleEscapePriority 拦截 Escape 但不提前关闭弹窗，提交完成后允许关闭", () => {
        const noop = vi.fn();
        const nodes = [imageNode("img-1"), imageNode("img-2")];
        const selected = new Set(["img-1", "img-2"]);

        const { result } = renderHook(() => {
            const ui = useCanvasUiStore();
            return useCanvasExtraTools(
                {
                    message: { warning: noop, success: noop, error: noop, loading: () => noop } as never,
                    projectId: "p1",
                    effectiveConfig: {} as never,
                    nodes,
                    nodesRef: { current: nodes },
                    connectionsRef: { current: [] },
                    selectedNodeIds: selected,
                    selectedNodeIdsRef: { current: selected },
                    setConnections: noop,
                    setSelectedNodeIds: noop,
                    setSelectedConnectionId: noop,
                    commitProjectPatch: noop,
                    batchConnectActive: ui.batchConnectActive,
                    setBatchConnectActive: ui.setBatchConnectActive,
                    interactionMode: ui.interactionMode,
                    cancelInteractionMode: ui.cancelInteractionMode,
                },
                {
                    getCanvasCenter: () => ({ x: 0, y: 0 }),
                    createImageFileNode: vi.fn(),
                },
            );
        });

        act(() => {
            result.current.setCollageOpen(true);
            result.current.setCollageSubmitting(true);
        });
        let handled = false;
        act(() => {
            handled = result.current.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.collageOpen).toBe(true);

        act(() => {
            result.current.setCollageSubmitting(false);
            handled = result.current.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.collageOpen).toBe(false);
    });

    test("openCompareForPair 在单选状态下打开双图对比且关闭时自动清空 compareOverrideItems", () => {
        const noop = vi.fn();
        const before = imageNode("img-before");
        const after = imageNode("img-after");
        const nodes = [before, after];
        const selected = new Set(["img-after"]);

        const { result } = renderHook(() => {
            const ui = useCanvasUiStore();
            return useCanvasExtraTools(
                {
                    message: { warning: noop, success: noop, error: noop, loading: () => noop } as never,
                    projectId: "p1",
                    effectiveConfig: {} as never,
                    nodes,
                    nodesRef: { current: nodes },
                    connectionsRef: { current: [] },
                    selectedNodeIds: selected,
                    selectedNodeIdsRef: { current: selected },
                    setConnections: noop,
                    setSelectedNodeIds: noop,
                    setSelectedConnectionId: noop,
                    commitProjectPatch: noop,
                    batchConnectActive: ui.batchConnectActive,
                    setBatchConnectActive: ui.setBatchConnectActive,
                    interactionMode: ui.interactionMode,
                    cancelInteractionMode: ui.cancelInteractionMode,
                },
                {
                    getCanvasCenter: () => ({ x: 0, y: 0 }),
                    createImageFileNode: vi.fn(),
                },
            );
        });

        expect(result.current.compareImageItems).toHaveLength(1);
        act(() => {
            result.current.openCompareForPair(before, after);
        });
        expect(result.current.compareOpen).toBe(true);
        expect(result.current.compareImageItems.map((item) => item.id)).toEqual(["img-before", "img-after"]);

        act(() => {
            result.current.setCompareOpen(false);
        });
        expect(result.current.compareOpen).toBe(false);
        expect(result.current.compareImageItems.map((item) => item.id)).toEqual(["img-after"]);
    });
});
