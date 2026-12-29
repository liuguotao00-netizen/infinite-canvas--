import { renderHook } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { useCanvasShortcuts } from "./use-canvas-shortcuts";

function createShortcutOptions() {
    const node: CanvasNodeData = {
        id: "n-1",
        type: CanvasNodeType.Image,
        title: "图片1",
        position: { x: 0, y: 0 },
        width: 400,
        height: 300,
        metadata: { content: "https://cdn.example/1.png", status: "success" },
    };
    const toolRun = vi.fn();
    const deleteNodes = vi.fn();
    const setDialogNodeId = vi.fn();
    return {
        toolRun,
        deleteNodes,
        setDialogNodeId,
        options: {
            selectedNodeIdsRef: { current: new Set([node.id]) },
            nodesRef: { current: [node] },
            clipboardRef: { current: null },
            selectedConnectionId: null,
            setSelectedConnectionId: vi.fn(),
            setContextMenu: vi.fn(),
            setSelectionBox: vi.fn(),
            setNodeCreatePosition: vi.fn(),
            setHoveredNodeId: vi.fn(),
            setToolbarNodeId: vi.fn(),
            setDialogNodeId,
            setInfoNodeId: vi.fn(),
            setCropNodeId: vi.fn(),
            copySelectedNodes: vi.fn(),
            pasteCopiedNodes: vi.fn(() => false),
            pasteSystemClipboard: vi.fn(async () => {}),
            deleteNodes,
            editor: {
                tools: { run: toolRun },
            } as never,
        },
    };
}

describe("useCanvasShortcuts", () => {
    afterEach(() => {
        document.body.innerHTML = "";
    });

    test("按下 Cmd/Ctrl + D 调用 editor.tools.run(duplicateVariant) 并阻止默认行为", () => {
        const ctx = createShortcutOptions();
        renderHook(() => useCanvasShortcuts(ctx.options));

        const event = new KeyboardEvent("keydown", { key: "d", metaKey: true, cancelable: true, bubbles: true });
        window.dispatchEvent(event);

        expect(ctx.toolRun).toHaveBeenCalledWith("duplicateVariant");
        expect(event.defaultPrevented).toBe(true);
    });

    test("存在可见阻塞 Modal 时除 Escape 外暂停画布快捷键", () => {
        const ctx = createShortcutOptions();
        renderHook(() => useCanvasShortcuts(ctx.options));

        const modalWrap = document.createElement("div");
        modalWrap.className = "ant-modal-wrap";
        const modal = document.createElement("div");
        modal.className = "ant-modal";
        modalWrap.appendChild(modal);
        document.body.appendChild(modalWrap);

        window.dispatchEvent(new KeyboardEvent("keydown", { key: "d", metaKey: true, bubbles: true }));
        window.dispatchEvent(new KeyboardEvent("keydown", { key: "a", metaKey: true, bubbles: true }));
        window.dispatchEvent(new KeyboardEvent("keydown", { key: "Delete", bubbles: true }));

        expect(ctx.toolRun).not.toHaveBeenCalled();
        expect(ctx.deleteNodes).not.toHaveBeenCalled();

        window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        expect(ctx.toolRun).toHaveBeenCalledWith("clearSelection");
        expect(ctx.setDialogNodeId).toHaveBeenCalledWith(null);
    });
});
