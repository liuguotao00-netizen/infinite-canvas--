"use client";

import { useEffect, type Dispatch, type MutableRefObject, type SetStateAction } from "react";

import type { CanvasConnection, CanvasNodeData, ConnectionHandle, ContextMenuState, Position, SelectionBox } from "@/types/canvas";
import type { CanvasClipboard } from "../utils/canvas-clipboard";

type UseCanvasShortcutsOptions = {
    selectedNodeIdsRef: MutableRefObject<Set<string>>;
    nodesRef: MutableRefObject<CanvasNodeData[]>;
    clipboardRef: MutableRefObject<CanvasClipboard | null>;
    selectedConnectionId: string | null;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setContextMenu: Dispatch<SetStateAction<ContextMenuState | null>>;
    setSelectionBox: Dispatch<SetStateAction<SelectionBox | null>>;
    setNodeCreatePosition: Dispatch<SetStateAction<Position | null>>;
    setConnecting: (next: ConnectionHandle | null) => void;
    setHoveredNodeId: Dispatch<SetStateAction<string | null>>;
    setToolbarNodeId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setInfoNodeId: Dispatch<SetStateAction<string | null>>;
    setCropNodeId: Dispatch<SetStateAction<string | null>>;
    setMaskEditNodeId: Dispatch<SetStateAction<string | null>>;
    setPendingConnectionCreate: (value: null) => void;
    copySelectedNodes: (event: ClipboardEvent) => void;
    pasteCopiedNodes: () => boolean;
    pasteSystemClipboard: (data: DataTransfer) => Promise<void>;
    undoCanvas: () => void;
    redoCanvas: () => void;
    createGroupFromSelection: () => void;
    deleteNodes: (ids: Set<string>) => void;
    deleteConnection: (id: string) => void;
    zoomCanvasIn: () => void;
    zoomCanvasOut: () => void;
    zoomToActualSize: () => void;
    fitCanvasContent: () => void;
};

/** 画布键盘与剪贴板快捷键（复制/粘贴/撤销/重做/全选/删除/Esc）。 */
export function useCanvasShortcuts({
    selectedNodeIdsRef,
    nodesRef,
    clipboardRef,
    selectedConnectionId,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setContextMenu,
    setSelectionBox,
    setNodeCreatePosition,
    setConnecting,
    setHoveredNodeId,
    setToolbarNodeId,
    setDialogNodeId,
    setInfoNodeId,
    setCropNodeId,
    setMaskEditNodeId,
    setPendingConnectionCreate,
    copySelectedNodes,
    pasteCopiedNodes,
    pasteSystemClipboard,
    undoCanvas,
    redoCanvas,
    createGroupFromSelection,
    deleteNodes,
    deleteConnection,
    zoomCanvasIn,
    zoomCanvasOut,
    zoomToActualSize,
    fitCanvasContent,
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
                    if (!isTextEditingTarget) zoomCanvasIn();
                    return;
                }
                if (isModifierShortcut && !event.altKey && (key === "-" || key === "_" || event.code === "NumpadSubtract")) {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) zoomCanvasOut();
                    return;
                }
                if (isModifierShortcut && !event.altKey && (key === "0" || event.code === "Numpad0")) {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) zoomToActualSize();
                    return;
                }
                if (isModifierShortcut && !event.altKey && key === "2") {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    if (!isTextEditingTarget) fitCanvasContent();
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
                if (data.getData("application/x-mfncanvas-nodes") !== clipboardRef.current?.token || !pasteCopiedNodes()) void pasteSystemClipboard(data);
                return;
            }

            const key = event.key.toLowerCase();
            const isModifierShortcut = event.metaKey || event.ctrlKey;

            if (isModifierShortcut && !event.altKey && key === "z") {
                event.preventDefault();
                if (event.shiftKey) redoCanvas();
                else undoCanvas();
                return;
            }

            if (isModifierShortcut && !event.altKey && key === "y") {
                event.preventDefault();
                redoCanvas();
                return;
            }

            if (isModifierShortcut && !event.altKey && key === "a") {
                event.preventDefault();
                setSelectedNodeIds(new Set(nodesRef.current.map((node) => node.id)));
                setSelectedConnectionId(null);
                setContextMenu(null);
                setSelectionBox(null);
                return;
            }

            if (isModifierShortcut && !event.altKey && key === "g") {
                event.preventDefault();
                createGroupFromSelection();
                return;
            }

            if (event.key === "Delete" || event.key === "Backspace") {
                if (selectedNodeIdsRef.current.size) {
                    deleteNodes(new Set(selectedNodeIdsRef.current));
                } else if (selectedConnectionId) {
                    deleteConnection(selectedConnectionId);
                }
            }

            if (event.key === "Escape") {
                setSelectedNodeIds(new Set());
                setSelectedConnectionId(null);
                setContextMenu(null);
                setNodeCreatePosition(null);
                setSelectionBox(null);
                setConnecting(null);
                setHoveredNodeId(null);
                setToolbarNodeId(null);
                setDialogNodeId(null);
                setInfoNodeId(null);
                setCropNodeId(null);
                setMaskEditNodeId(null);
                setPendingConnectionCreate(null);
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
        createGroupFromSelection,
        deleteConnection,
        deleteNodes,
        nodesRef,
        pasteCopiedNodes,
        pasteSystemClipboard,
        redoCanvas,
        selectedConnectionId,
        selectedNodeIdsRef,
        setConnecting,
        setContextMenu,
        setCropNodeId,
        setDialogNodeId,
        setHoveredNodeId,
        setInfoNodeId,
        setMaskEditNodeId,
        setNodeCreatePosition,
        setPendingConnectionCreate,
        setSelectedConnectionId,
        setSelectedNodeIds,
        setSelectionBox,
        setToolbarNodeId,
        undoCanvas,
        zoomCanvasIn,
        zoomCanvasOut,
        zoomToActualSize,
        fitCanvasContent,
    ]);
}
