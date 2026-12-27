import { useEffect, type Dispatch, type MutableRefObject, type SetStateAction } from "react";

import type { CanvasNodeData, ContextMenuState, Position, SelectionBox } from "@/shared/types/canvas";
import type { CanvasClipboard } from "../utils/canvas-clipboard";

type UseCanvasShortcutsOptions = {
    selectedNodeIdsRef: MutableRefObject<Set<string>>;
    nodesRef: MutableRefObject<CanvasNodeData[]>;
    clipboardRef: MutableRefObject<CanvasClipboard | null>;
    selectedConnectionId: string | null;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setContextMenu: Dispatch<SetStateAction<ContextMenuState | null>>;
    setSelectionBox: Dispatch<SetStateAction<SelectionBox | null>>;
    setNodeCreatePosition: Dispatch<SetStateAction<Position | null>>;
    setHoveredNodeId: Dispatch<SetStateAction<string | null>>;
    setToolbarNodeId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setInfoNodeId: Dispatch<SetStateAction<string | null>>;
    setCropNodeId: Dispatch<SetStateAction<string | null>>;
    setMaskEditNodeId: Dispatch<SetStateAction<string | null>>;
    copySelectedNodes: (event: ClipboardEvent) => void;
    pasteCopiedNodes: (token?: string) => boolean;
    pasteSystemClipboard: (data: DataTransfer) => Promise<void>;
    deleteNodes?: (ids: ReadonlySet<string>) => unknown;
    editor: import("@/features/canvas/editor/canvas-editor").CanvasEditor;
};

/** 画布键盘与剪贴板快捷键（复制/粘贴/撤销/重做/全选/删除/Esc）。 */
export function useCanvasShortcuts({
    selectedNodeIdsRef,
    nodesRef,
    clipboardRef,
    selectedConnectionId,
    setSelectedConnectionId,
    setContextMenu,
    setSelectionBox,
    setNodeCreatePosition,
    setHoveredNodeId,
    setToolbarNodeId,
    setDialogNodeId,
    setInfoNodeId,
    setCropNodeId,
    setMaskEditNodeId,
    copySelectedNodes,
    pasteCopiedNodes,
    pasteSystemClipboard,
    deleteNodes,
    editor,
}: UseCanvasShortcutsOptions) {
    useEffect(() => {
        const handleShortcut = (event: KeyboardEvent | ClipboardEvent) => {
            const isClipboard = event instanceof ClipboardEvent;
            const eventTarget = isClipboard ? document.activeElement : event.target;
            const target = eventTarget instanceof Element ? eventTarget : null;
            const targetNodeId = target?.closest<HTMLElement>("[data-node-id]")?.dataset.nodeId;
            const isSelectedVideo = target instanceof HTMLVideoElement && Boolean(targetNodeId && selectedNodeIdsRef.current.has(targetNodeId));
            const isTextEditingTarget = target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement || target instanceof HTMLSelectElement || Boolean(target?.closest("[contenteditable='true']"));

            if (!isClipboard) {
                const key = event.key.toLowerCase();
                const isModifierShortcut = event.metaKey || event.ctrlKey;
                if (isModifierShortcut && !event.altKey && (key === "+" || key === "=" || event.code === "NumpadAdd")) {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) editor.tools.run("zoomIn");
                    return;
                }
                if (isModifierShortcut && !event.altKey && (key === "-" || key === "_" || event.code === "NumpadSubtract")) {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) editor.tools.run("zoomOut");
                    return;
                }
                if (isModifierShortcut && !event.altKey && (key === "0" || event.code === "Numpad0")) {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) editor.tools.run("zoomActual");
                    return;
                }
                if (isModifierShortcut && !event.altKey && key === "2") {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) editor.tools.run("fitContent");
                    return;
                }
                if (isModifierShortcut && !event.altKey && key === "3") {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) editor.tools.run("fitSelection");
                    return;
                }
            }

            if (isTextEditingTarget || (target?.closest("[data-canvas-no-zoom]") && !isSelectedVideo)) return;

            if (isClipboard) {
                const data = event.clipboardData;
                if (event.defaultPrevented || !data) return;
                if (event.type === "copy") {
                    const selection = window.getSelection();
                    if (selection && !selection.isCollapsed && selection.toString()) return;
                    copySelectedNodes(event);
                    return;
                }
                event.preventDefault();
                const token = data.getData("application/x-mfncanvas-nodes");
                if (token) {
                    // 不透明标记匹配当前复制包或同一账号持久复制包时走画布粘贴；系统内容已变化时 token 为空。
                    pasteCopiedNodes(token);
                    return;
                }
                if (!pasteCopiedNodes()) void pasteSystemClipboard(data);
                return;
            }

            const key = event.key.toLowerCase();
            const isModifierShortcut = event.metaKey || event.ctrlKey;

            if (isModifierShortcut && !event.altKey && (key === "z" || key === "y")) {
                event.preventDefault();
                editor.tools.run(key === "y" || event.shiftKey ? "redo" : "undo");
                return;
            }

            if (isModifierShortcut && !event.altKey && key === "a") {
                event.preventDefault();
                editor.tools.run("selectAll");
                setContextMenu(null);
                setSelectionBox(null);
                return;
            }

            if (isModifierShortcut && !event.altKey && key === "g") {
                event.preventDefault();
                editor.tools.run("createGroup");
                return;
            }

            if (event.key === "Delete" || event.key === "Backspace") {
                if (selectedNodeIdsRef.current.size) {
                    if (deleteNodes) deleteNodes(selectedNodeIdsRef.current);
                    else editor.tools.run("delete", selectedNodeIdsRef.current);
                } else if (selectedConnectionId) editor.tools.run("deleteConnection");
            }

            if (event.key === "Escape") {
                editor.tools.run("clearSelection");
                setSelectedConnectionId(null);
                setContextMenu(null);
                setNodeCreatePosition(null);
                setSelectionBox(null);
                setHoveredNodeId(null);
                setToolbarNodeId(null);
                setDialogNodeId(null);
                setInfoNodeId(null);
                setCropNodeId(null);
                setMaskEditNodeId(null);
            }
        };

        window.addEventListener("keydown", handleShortcut, true);
        window.addEventListener("copy", handleShortcut);
        window.addEventListener("paste", handleShortcut);
        return () => {
            window.removeEventListener("keydown", handleShortcut, true);
            window.removeEventListener("copy", handleShortcut);
            window.removeEventListener("paste", handleShortcut);
        };
    }, [
        clipboardRef,
        copySelectedNodes,
        deleteNodes,
        nodesRef,
        pasteCopiedNodes,
        pasteSystemClipboard,
        editor,
        selectedConnectionId,
        selectedNodeIdsRef,
        setContextMenu,
        setCropNodeId,
        setDialogNodeId,
        setHoveredNodeId,
        setInfoNodeId,
        setMaskEditNodeId,
        setNodeCreatePosition,
        setSelectedConnectionId,
        setSelectionBox,
        setToolbarNodeId,
    ]);
}
