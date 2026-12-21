"use client";

import { useCallback, useRef } from "react";
import { nanoid } from "nanoid";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { buildCanvasClipboard, buildPastedCanvasNodes, CANVAS_CLIPBOARD_TYPE, type CanvasClipboard } from "../utils/canvas-clipboard";

type UseCanvasClipboardOptions = {
    selectedNodeIdsRef: { current: Set<string> };
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    getCanvasCenter: () => Position;
    setNodes: (updater: (prev: CanvasNodeData[]) => CanvasNodeData[]) => void;
    setConnections: (updater: (prev: CanvasConnection[]) => CanvasConnection[]) => void;
    setSelectedNodeIds: (ids: Set<string>) => void;
    setSelectedConnectionId: (id: string | null) => void;
    setContextMenu: (menu: null) => void;
    setDialogNodeId: (id: string | null) => void;
};

/** 画布节点/连线的复制粘贴（内部剪贴板与系统剪贴板协同）。 */
export function useCanvasClipboard({
    selectedNodeIdsRef,
    nodesRef,
    connectionsRef,
    getCanvasCenter,
    setNodes,
    setConnections,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setContextMenu,
    setDialogNodeId,
}: UseCanvasClipboardOptions) {
    const clipboardRef = useRef<CanvasClipboard | null>(null);

    const copySelectedNodes = useCallback(
        (event: ClipboardEvent) => {
            const selectedIds = selectedNodeIdsRef.current;
            if (!selectedIds.size || !event.clipboardData) return;

            const token = nanoid();
            const clipboard = buildCanvasClipboard(nodesRef.current, connectionsRef.current, selectedIds, token);
            if (!clipboard) return;

            event.clipboardData.setData(CANVAS_CLIPBOARD_TYPE, token);
            event.preventDefault();
            clipboardRef.current = clipboard;
        },
        [connectionsRef, nodesRef, selectedNodeIdsRef],
    );

    const pasteCopiedNodes = useCallback(() => {
        const clipboard = clipboardRef.current;
        if (!clipboard?.nodes.length) return false;

        const center = getCanvasCenter();
        const { pastedNodes, nextConnections } = buildPastedCanvasNodes(clipboard, center);

        setNodes((prev) => [...prev, ...pastedNodes]);
        setConnections((prev) => [...prev, ...nextConnections]);
        setSelectedNodeIds(new Set(pastedNodes.map((node) => node.id)));
        setSelectedConnectionId(null);
        setContextMenu(null);
        setDialogNodeId(pastedNodes[0]?.type === CanvasNodeType.Group ? null : pastedNodes[0]?.id || null);
        return true;
    }, [getCanvasCenter, setConnections, setContextMenu, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds]);

    return { clipboardRef, copySelectedNodes, pasteCopiedNodes };
}
