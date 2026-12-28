// @vitest-environment jsdom
import { StrictMode, createElement, type ReactNode } from "react";
import { act, renderHook } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";
import { CanvasNodeType, type CanvasNodeData, type ContextMenuState, type SelectionBox } from "@/shared/types/canvas";
import { useCanvasExtraTools } from "./use-canvas-extra-tools";
import { useCanvasUiStore } from "./use-canvas-ui-store";

const SAMPLE_SELECTION_BOX: SelectionBox = {
    startWorldX: 0,
    startWorldY: 0,
    currentWorldX: 80,
    currentWorldY: 60,
    strategy: "replace",
    hitMode: "contain",
    initialSelectedNodeIds: [],
};

const SAMPLE_CONTEXT_MENU: ContextMenuState = {
    type: "node",
    x: 120,
    y: 160,
    nodeId: "n1",
};

const SAMPLE_PENDING_CONNECTION: PendingConnectionCreate = {
    connection: { nodeId: "n1", handleType: "source" },
    position: { x: 240, y: 180 },
    quick: false,
};

function StrictWrapper({ children }: { children: ReactNode }) {
    return createElement(StrictMode, null, children);
}

describe("useCanvasUiStore（xstate 交互模态单源与 StrictMode 防护）", () => {
    test("React StrictMode 双挂载后 actor 仍保持活跃，setter 与互斥抢占正常工作不卡死", () => {
        const { result, unmount } = renderHook(() => useCanvasUiStore(), { wrapper: StrictWrapper });

        expect(result.current.interactionMode).toBe("idle");
        expect(result.current.batchConnectActive).toBe(false);

        act(() => {
            result.current.setBatchConnectActive(true);
        });
        expect(result.current.interactionMode).toBe("batchConnecting");
        expect(result.current.batchConnectActive).toBe(true);

        // 打开右键菜单应互斥关闭批连模式
        act(() => {
            result.current.setContextMenu(SAMPLE_CONTEXT_MENU);
        });
        expect(result.current.interactionMode).toBe("contextMenu");
        expect(result.current.batchConnectActive).toBe(false);
        expect(result.current.contextMenu).toEqual(SAMPLE_CONTEXT_MENU);

        // 切入选框同步更新 selectionBoxRef，取消后归零
        act(() => {
            result.current.setSelectionBox(SAMPLE_SELECTION_BOX);
        });
        expect(result.current.interactionMode).toBe("selecting");
        expect(result.current.contextMenu).toBeNull();
        expect(result.current.selectionBoxRef.current).toEqual(SAMPLE_SELECTION_BOX);

        act(() => {
            result.current.cancelInteractionMode();
        });
        expect(result.current.interactionMode).toBe("idle");
        expect(result.current.selectionBox).toBeNull();
        expect(result.current.selectionBoxRef.current).toBeNull();

        unmount();
    });

    test("同一事件循环内连续调用函数式 setter 始终读取最新 actor 快照，不读陈旧闭包", () => {
        const { result } = renderHook(() => useCanvasUiStore(), { wrapper: StrictWrapper });

        act(() => {
            result.current.setConnectingParams({ nodeId: "n1", handleType: "source" });
            result.current.setConnectionTargetNodeId((prev) => (prev === null ? "n2" : "unexpected"));
            result.current.setConnectionTargetNodeId((prev) => (prev === "n2" ? "n3" : "unexpected"));
        });
        expect(result.current.interactionMode).toBe("connecting");
        expect(result.current.connectionTargetNodeId).toBe("n3");

        // 连续 toggle batchConnectActive：false -> true -> false
        act(() => {
            result.current.setBatchConnectActive((prev) => !prev);
            result.current.setBatchConnectActive((prev) => !prev);
        });
        expect(result.current.interactionMode).toBe("idle");
        expect(result.current.batchConnectActive).toBe(false);

        // 拖线转 pendingConnectionMenu 后同批次调 setConnectingParams(null) 不误关菜单
        act(() => {
            result.current.setConnectingParams({ nodeId: "n1", handleType: "source" });
            result.current.setPendingConnectionCreate(SAMPLE_PENDING_CONNECTION);
            result.current.setConnectingParams(null);
        });
        expect(result.current.interactionMode).toBe("pendingConnectionMenu");
        expect(result.current.pendingConnectionCreate).toEqual(SAMPLE_PENDING_CONNECTION);
    });

    test("useCanvasExtraTools 的 handleEscapePriority 严格按「活跃交互模态 -> focusMode -> false」分层退场，且 focusMode 正交", () => {
        const noop = vi.fn();
        const { result } = renderHook(
            () => {
                const ui = useCanvasUiStore();
                const extraTools = useCanvasExtraTools(
                    {
                        message: { warning: noop, success: noop, error: noop, loading: () => noop } as never,
                        projectId: "p1",
                        effectiveConfig: {} as never,
                        nodes: [],
                        nodesRef: { current: [] },
                        connectionsRef: { current: [] },
                        selectedNodeIds: new Set(["n1", "n2"]),
                        selectedNodeIdsRef: { current: new Set(["n1", "n2"]) },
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
                return { ui, extraTools };
            },
            { wrapper: StrictWrapper },
        );

        // 开启 focusMode 后仍可正常进入批连/拖拽等交互模态（正交不互斥）
        act(() => {
            result.current.extraTools.toggleFocusMode();
            result.current.extraTools.startBatchConnect();
        });
        expect(result.current.extraTools.focusMode).toBe(true);
        expect(result.current.extraTools.batchConnectActive).toBe(true);
        expect(result.current.ui.interactionMode).toBe("batchConnecting");

        // 第 1 次 Esc：优先退出 batchConnecting，保留 focusMode
        let handled = false;
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.ui.interactionMode).toBe("idle");
        expect(result.current.extraTools.batchConnectActive).toBe(false);
        expect(result.current.extraTools.focusMode).toBe(true);

        // 验证其余 4 种优先退场模态也先于 focusMode 退出
        const priorityEnters: Array<() => void> = [
            () => result.current.ui.setReferencePickerNodeId("n1"),
            () => result.current.ui.setPendingConnectionCreate(SAMPLE_PENDING_CONNECTION),
            () => result.current.ui.setContextMenu(SAMPLE_CONTEXT_MENU),
            () => result.current.ui.setNodeCreatePosition({ x: 10, y: 20 }),
        ];
        for (const enter of priorityEnters) {
            act(enter);
            expect(result.current.ui.interactionMode).not.toBe("idle");
            act(() => {
                handled = result.current.extraTools.handleEscapePriority();
            });
            expect(handled).toBe(true);
            expect(result.current.ui.interactionMode).toBe("idle");
            expect(result.current.extraTools.focusMode).toBe(true);
        }

        // 第 2 次 Esc（idle 下）：退出 focusMode
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(true);
        expect(result.current.extraTools.focusMode).toBe(false);

        // 第 3 次 Esc：返回 false，交由 useCanvasShortcuts 清空选区与弹窗
        act(() => {
            handled = result.current.extraTools.handleEscapePriority();
        });
        expect(handled).toBe(false);
    });

    test("离开 pendingConnectionMenu 到任意其他状态时单源触发清理回调，彻底杜绝租约泄漏死锁", () => {
        const optionLeave = vi.fn();
        const registeredLeave = vi.fn();
        const { result } = renderHook(() => useCanvasUiStore({ onLeavePendingConnectionMenu: optionLeave }), {
            wrapper: StrictWrapper,
        });

        let unregister: () => void = () => undefined;
        act(() => {
            unregister = result.current.registerPendingConnectionMenuLeaveHandler(registeredLeave);
        });

        // 1. 进入 pendingConnectionMenu 后被 Alt+L 抢占切入 batchConnecting
        act(() => {
            result.current.setPendingConnectionCreate(SAMPLE_PENDING_CONNECTION);
        });
        expect(result.current.interactionMode).toBe("pendingConnectionMenu");
        expect(optionLeave).not.toHaveBeenCalled();
        expect(registeredLeave).not.toHaveBeenCalled();

        act(() => {
            result.current.setBatchConnectActive(true);
        });
        expect(result.current.interactionMode).toBe("batchConnecting");
        expect(optionLeave).toHaveBeenCalledTimes(1);
        expect(registeredLeave).toHaveBeenCalledTimes(1);

        // 2. 其他状态互切不误触发 pendingConnectionMenu 清理
        act(() => {
            result.current.setContextMenu(SAMPLE_CONTEXT_MENU);
            result.current.cancelInteractionMode();
        });
        expect(optionLeave).toHaveBeenCalledTimes(1);
        expect(registeredLeave).toHaveBeenCalledTimes(1);

        // 3. 退订后再次离开 pendingConnectionMenu 仅触发剩余监听方
        act(() => {
            unregister();
            result.current.setPendingConnectionCreate(SAMPLE_PENDING_CONNECTION);
            result.current.setContextMenu(SAMPLE_CONTEXT_MENU);
        });
        expect(optionLeave).toHaveBeenCalledTimes(2);
        expect(registeredLeave).toHaveBeenCalledTimes(1);
    });

    test("选区清空自动退出 batchConnecting，图片数跌破 2 张自动复位 collageOpen", () => {
        const noop = vi.fn();
        const imageNode = (id: string): CanvasNodeData => ({
            id,
            type: CanvasNodeType.Image,
            title: id,
            position: { x: 0, y: 0 },
            width: 200,
            height: 200,
            metadata: { content: `https://cdn.example/${id}.png` },
        });
        const nodes: CanvasNodeData[] = [imageNode("img-1"), imageNode("img-2")];
        const selectedRef = { current: new Set(["img-1", "img-2"]) };

        const { result, rerender } = renderHook(
            ({ selected }: { selected: Set<string> }) => {
                selectedRef.current = selected;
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
                return { ui, extraTools };
            },
            { initialProps: { selected: new Set(["img-1", "img-2"]) }, wrapper: StrictWrapper },
        );

        act(() => {
            result.current.extraTools.startBatchConnect();
            result.current.extraTools.setCollageOpen(true);
        });
        expect(result.current.extraTools.batchConnectActive).toBe(true);
        expect(result.current.extraTools.collageOpen).toBe(true);

        // 选区降为 1 张图片：collageOpen 自动归 false，batchConnect 仍可等待最后一步或继续
        rerender({ selected: new Set(["img-1"]) });
        expect(result.current.extraTools.collageOpen).toBe(false);
        expect(result.current.extraTools.batchConnectActive).toBe(true);

        // 选区彻底清空：batchConnectActive 自动退回 idle
        rerender({ selected: new Set<string>() });
        expect(result.current.extraTools.batchConnectActive).toBe(false);
        expect(result.current.ui.interactionMode).toBe("idle");
    });
});
