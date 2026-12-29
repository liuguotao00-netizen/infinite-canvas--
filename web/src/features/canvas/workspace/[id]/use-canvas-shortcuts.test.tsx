// @vitest-environment jsdom
import { fireEvent, render } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { useCanvasShortcuts } from "./use-canvas-shortcuts";

function setupShortcuts(overrides?: { onEscapePriority?: () => boolean; cancelInteractionMode?: () => void }) {
    const runTool = vi.fn();
    const editor = {
        tools: { run: runTool },
    } as unknown as Parameters<typeof useCanvasShortcuts>[0]["editor"];
    const noop = vi.fn();

    function Harness() {
        useCanvasShortcuts({
            selectedNodeIdsRef: { current: new Set() },
            nodesRef: { current: [] },
            clipboardRef: { current: null },
            selectedConnectionId: null,
            setSelectedConnectionId: noop,
            setContextMenu: noop,
            setSelectionBox: noop,
            setNodeCreatePosition: noop,
            setHoveredNodeId: noop,
            setToolbarNodeId: noop,
            setDialogNodeId: noop,
            setInfoNodeId: noop,
            setCropNodeId: noop,
            copySelectedNodes: noop,
            pasteCopiedNodes: () => false,
            pasteSystemClipboard: async () => undefined,
            onEscapePriority: overrides?.onEscapePriority,
            cancelInteractionMode: overrides?.cancelInteractionMode,
            editor,
        });
        return (
            <div>
                <div data-testid="canvas-surface" tabIndex={0} />
                <div data-canvas-no-zoom>
                    <button type="button" data-testid="overlay-button">抽屉内按钮</button>
                </div>
                <input data-testid="text-input" />
                <div data-testid="editable-div" contentEditable="true" suppressContentEditableWarning />
            </div>
        );
    }

    const rendered = render(<Harness />);
    return { ...rendered, runTool };
}

describe("useCanvasShortcuts 全局快捷键隔离边界", () => {
    test("Mod+F、Shift+Mod+F 与 Alt+L 在 [data-canvas-no-zoom] 与可编辑元素内绝不穿透，在画布区正常触发", () => {
        const { getByTestId, runTool } = setupShortcuts();

        const blockedTargets = [
            getByTestId("overlay-button"),
            getByTestId("text-input"),
            getByTestId("editable-div"),
        ];

        for (const target of blockedTargets) {
            fireEvent.keyDown(target, { key: "f", metaKey: true });
            fireEvent.keyDown(target, { key: "f", metaKey: true, shiftKey: true });
            fireEvent.keyDown(target, { key: "l", code: "KeyL", altKey: true });
        }
        expect(runTool).not.toHaveBeenCalled();

        const surface = getByTestId("canvas-surface");
        fireEvent.keyDown(surface, { key: "f", metaKey: true });
        fireEvent.keyDown(surface, { key: "f", metaKey: true, shiftKey: true });
        fireEvent.keyDown(surface, { key: "l", code: "KeyL", altKey: true });

        expect(runTool).toHaveBeenNthCalledWith(1, "searchNodes");
        expect(runTool).toHaveBeenNthCalledWith(2, "toggleFocusMode");
        expect(runTool).toHaveBeenNthCalledWith(3, "startBatchConnect");
    });

    test("Escape 被 onEscapePriority 消费时阻断后续捕获监听且不清选区；未消费时回退清空选区", () => {
        const onEscapePriority = vi.fn(() => true);
        const cancelInteractionMode = vi.fn();
        const { getByTestId, runTool, unmount } = setupShortcuts({ onEscapePriority, cancelInteractionMode });

        const trailingCaptureSpy = vi.fn();
        window.addEventListener("keydown", trailingCaptureSpy, true);
        try {
            const surface = getByTestId("canvas-surface");
            fireEvent.keyDown(surface, { key: "Escape" });

            expect(onEscapePriority).toHaveBeenCalledTimes(1);
            expect(runTool).not.toHaveBeenCalledWith("clearSelection");
            expect(cancelInteractionMode).not.toHaveBeenCalled();
            expect(trailingCaptureSpy).not.toHaveBeenCalled();

            onEscapePriority.mockReturnValue(false);
            fireEvent.keyDown(surface, { key: "Escape" });
            expect(runTool).toHaveBeenCalledWith("clearSelection");
            expect(cancelInteractionMode).toHaveBeenCalledTimes(1);
        } finally {
            window.removeEventListener("keydown", trailingCaptureSpy, true);
            unmount();
        }
    });

    test("Mod+S、Mod+J 在任意位置触发；Mod+1 与 ? 仅在非文本编辑态触发", () => {
        const { getByTestId, runTool, unmount } = setupShortcuts();
        const surface = getByTestId("canvas-surface");
        const textInput = getByTestId("text-input");

        // 输入框内 Mod+S / Mod+J 仍生效（拦截浏览器保存 / 开关 Agent），但 ? 和 Mod+1 不误触
        fireEvent.keyDown(textInput, { key: "s", metaKey: true });
        fireEvent.keyDown(textInput, { key: "j", ctrlKey: true });
        fireEvent.keyDown(textInput, { key: "?" });
        fireEvent.keyDown(textInput, { key: "1", metaKey: true });
        expect(runTool).toHaveBeenNthCalledWith(1, "saveCanvas");
        expect(runTool).toHaveBeenNthCalledWith(2, "toggleAgent");
        expect(runTool).toHaveBeenCalledTimes(2);

        // 画布区 ? 呼出快捷键中心，Mod+1 恢复 100%
        fireEvent.keyDown(surface, { key: "?" });
        fireEvent.keyDown(surface, { key: "1", metaKey: true });
        expect(runTool).toHaveBeenNthCalledWith(3, "openShortcuts");
        expect(runTool).toHaveBeenNthCalledWith(4, "zoomActual");
        unmount();
    });
});
