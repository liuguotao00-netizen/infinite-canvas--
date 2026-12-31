import { useEffect, type Dispatch, type MutableRefObject, type SetStateAction } from "react";

import type { CanvasNodeData, ContextMenuState, Position, SelectionBox } from "@/shared/types/canvas";
import { parseCanvasClipboardToken, type CanvasClipboard } from "../utils/canvas-clipboard";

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
    copySelectedNodes: (event: ClipboardEvent) => void;
    pasteCopiedNodes: (token?: string, position?: Position) => boolean;
    pasteSystemClipboard: (data: DataTransfer) => Promise<void>;
    deleteNodes?: (ids: ReadonlySet<string>) => unknown;
    onEscapePriority?: () => boolean;
    cancelInteractionMode?: () => void;
    editor: import("@/features/canvas/editor/canvas-editor").CanvasEditor;
};

function isClipboardEvent(event: KeyboardEvent | ClipboardEvent): event is ClipboardEvent {
    return event.type === "copy" || event.type === "paste" || (typeof ClipboardEvent !== "undefined" && event instanceof ClipboardEvent);
}

/**
 * 检测当前是否存在阻断画布编辑快捷键的活跃全屏/模态弹窗（如 Antd Modal、搜索弹窗、拼图/草图/姿势库、3D 导演台）。
 * 当弹窗打开但焦点回落至 document.body 时，除 Esc 外统一暂停画布快捷键，防止误删或误改底层节点。
 */
function hasBlockingCanvasModal(): boolean {
    if (typeof document === "undefined") return false;
    if (document.querySelector('iframe[title="3D导演台"]')) return true;
    const dialogs = document.querySelectorAll<HTMLElement>('[role="dialog"][aria-modal="true"], .ant-modal-wrap');
    for (const el of dialogs) {
        if (el.classList.contains("ant-modal-wrap")) {
            if (el.style.display === "none") continue;
            if (el.querySelector(".ant-modal")) return true;
            continue;
        }
        if (el.style.display !== "none") return true;
    }
    return false;
}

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
    copySelectedNodes,
    pasteCopiedNodes,
    pasteSystemClipboard,
    deleteNodes,
    onEscapePriority,
    cancelInteractionMode,
    editor,
}: UseCanvasShortcutsOptions) {
    useEffect(() => {
        const handleShortcut = (event: KeyboardEvent | ClipboardEvent) => {
            const isClipboard = isClipboardEvent(event);
            const eventTarget = isClipboard ? document.activeElement : event.target;
            const target = eventTarget instanceof Element ? eventTarget : null;
            const targetNodeId = target?.closest<HTMLElement>("[data-node-id]")?.dataset.nodeId;
            const isSelectedVideo = target instanceof HTMLVideoElement && Boolean(targetNodeId && selectedNodeIdsRef.current.has(targetNodeId));
            const isContentEditable =
                (target instanceof HTMLElement && target.isContentEditable) ||
                Boolean(target?.closest("[contenteditable='true'], [contenteditable=''], [contenteditable='plaintext-only']"));
            const isTextEditingTarget =
                target instanceof HTMLInputElement ||
                target instanceof HTMLTextAreaElement ||
                target instanceof HTMLSelectElement ||
                isContentEditable;

            if (!isClipboard) {
                const key = event.key.toLowerCase();
                const isModifierShortcut = event.metaKey || event.ctrlKey;
                if (isModifierShortcut && !event.altKey && !event.shiftKey && key === "s") {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    editor.tools.run("saveCanvas");
                    return;
                }
                if (isModifierShortcut && !event.altKey && !event.shiftKey && key === "j") {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    editor.tools.run("toggleAgent");
                    return;
                }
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
                if (isModifierShortcut && !event.altKey && (key === "0" || key === "1" || event.code === "Numpad0" || event.code === "Numpad1")) {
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

            if (isClipboardEvent(event)) {
                const data = event.clipboardData;
                if (event.defaultPrevented || !data) return;
                if (event.type === "copy") {
                    const selection = window.getSelection();
                    if (selection && !selection.isCollapsed && selection.toString()) return;
                    copySelectedNodes(event);
                    return;
                }
                event.preventDefault();
                const token = parseCanvasClipboardToken(data);
                if (token) {
                    // 不透明标记匹配当前复制包或同一账号持久复制包时走画布粘贴；系统内容已变化时 token 为空。
                    pasteCopiedNodes(token);
                    return;
                }
                // 当系统剪贴板已有外部文件/图片或非空纯文本时，优先走系统粘贴，绝不被内存旧节点劫持。
                const hasExternalFiles = data.files.length > 0 || Array.from(data.items || []).some((item) => item.kind === "file");
                const hasExternalText = Boolean(data.getData("text/plain").trim());
                if (hasExternalFiles || hasExternalText) {
                    void pasteSystemClipboard(data);
                    return;
                }
                if (!pasteCopiedNodes()) void pasteSystemClipboard(data);
                return;
            }

            const key = event.key.toLowerCase();
            const isModifierShortcut = event.metaKey || event.ctrlKey;

            // 存在阻塞性模态弹窗时，仅允许 Esc 逐层关闭，暂停其余画布编辑/导航快捷键。
            if (key !== "escape" && hasBlockingCanvasModal()) return;

            if (isModifierShortcut && !event.altKey && event.shiftKey && key === "f") {
                event.preventDefault();
                event.stopImmediatePropagation();
                editor.tools.run("toggleFocusMode");
                return;
            }
            if (isModifierShortcut && !event.altKey && !event.shiftKey && key === "f") {
                event.preventDefault();
                event.stopImmediatePropagation();
                editor.tools.run("searchNodes");
                return;
            }
            if (!isModifierShortcut && !event.altKey && (event.key === "?" || (event.shiftKey && event.code === "Slash"))) {
                event.preventDefault();
                event.stopImmediatePropagation();
                editor.tools.run("openShortcuts");
                return;
            }
            if (!isModifierShortcut && event.altKey && !event.shiftKey && (key === "l" || event.code === "KeyL")) {
                event.preventDefault();
                event.stopImmediatePropagation();
                editor.tools.run("startBatchConnect");
                return;
            }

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

            if (!isModifierShortcut && !event.altKey && event.shiftKey && key === "s" && selectedNodeIdsRef.current.size >= 2) {
                event.preventDefault();
                editor.tools.run("createStack");
                return;
            }

            if (isModifierShortcut && !event.altKey && !event.shiftKey && key === "d") {
                if (selectedNodeIdsRef.current.size === 1) {
                    event.preventDefault();
                    editor.tools.run("duplicateVariant");
                }
                return;
            }

            if (event.key === "Delete" || event.key === "Backspace") {
                if (selectedNodeIdsRef.current.size) {
                    if (deleteNodes) deleteNodes(selectedNodeIdsRef.current);
                    else editor.tools.run("delete", selectedNodeIdsRef.current);
                } else if (selectedConnectionId) editor.tools.run("deleteConnection");
            }

            if (event.key === "Escape") {
                if (onEscapePriority?.()) {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    return;
                }
                editor.tools.run("clearSelection");
                setSelectedConnectionId(null);
                setContextMenu(null);
                setNodeCreatePosition(null);
                setSelectionBox(null);
                cancelInteractionMode?.();
                setHoveredNodeId(null);
                setToolbarNodeId(null);
                setDialogNodeId(null);
                setInfoNodeId(null);
                setCropNodeId(null);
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
        onEscapePriority,
        cancelInteractionMode,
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
        setNodeCreatePosition,
        setSelectedConnectionId,
        setSelectionBox,
        setToolbarNodeId,
    ]);
}
