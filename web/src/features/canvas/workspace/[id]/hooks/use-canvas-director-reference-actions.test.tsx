// @vitest-environment jsdom
import { fireEvent, renderHook } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { useCanvasDirectorReferenceActions } from "./use-canvas-director-reference-actions";

describe("useCanvasDirectorReferenceActions 引用选择模式零双 Escape 竞态", () => {
    test("进入 pickingReference 后不再独立挂载捕获阶段 window keydown 监听，Escape 交由唯一快捷键中枢驱动", () => {
        const setReferencePickerNodeId = vi.fn();
        const setSelectedNodeIds = vi.fn();
        const setDialogNodeId = vi.fn();
        const noop = vi.fn();

        const { result, unmount } = renderHook(() =>
            useCanvasDirectorReferenceActions(
                {
                    message: { info: noop, warning: noop, error: noop, success: noop, loading: () => noop } as never,
                    effectiveConfig: {} as never,
                    nodesRef: { current: [] },
                    setNodes: noop,
                    setConnections: noop,
                    commitProjectPatch: noop,
                    size: { width: 1200, height: 800 },
                    setSelectedNodeIds,
                    setSelectedConnectionId: noop,
                    setContextMenu: noop,
                    setToolbarNodeId: noop,
                    dialogNodeId: null,
                    setDialogNodeId,
                    openDirectorNodeId: null,
                    referencePickerNodeId: "node-1",
                    setReferencePickerNodeId,
                    connectionsRef: { current: [] },
                    projectId: "proj-1",
                },
                {
                    mediaReferencePanel: undefined,
                    referenceConnectedNodeIds: new Set(),
                },
            ),
        );

        // 派发 Escape 不应被本 hook 私有监听截胡，确保快捷键中枢唯一掌管退场顺序
        fireEvent.keyDown(window, { key: "Escape" });
        expect(setReferencePickerNodeId).not.toHaveBeenCalled();

        // 显式调用退出回调（顶部提示条按钮）仍正常恢复选区并打开输入框
        result.current.exitNodeReferenceSelection();
        expect(setSelectedNodeIds).toHaveBeenCalledWith(new Set(["node-1"]));
        expect(setDialogNodeId).toHaveBeenCalledWith("node-1");
        expect(setReferencePickerNodeId).toHaveBeenCalledWith(null);

        unmount();
    });
});
