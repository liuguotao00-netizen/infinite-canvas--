import { useCallback, useRef } from "react";
import { nanoid } from "nanoid";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { buildCanvasClipboard, buildPastedCanvasNodes, CANVAS_CLIPBOARD_MAX_ITEMS, CANVAS_CLIPBOARD_TYPE, canvasClipboardSelectionSize, type CanvasClipboard } from "../utils/canvas-clipboard";
import { loadCanvasClipboard, saveCanvasClipboard } from "../../services/canvas-clipboard-store";
import type { CanvasDocumentCommitOptions, CanvasDocumentCommitResult, CanvasDocumentPatch } from "../../services/canvas-document-commands";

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
    commitProjectPatch: (patch: CanvasDocumentPatch, options?: CanvasDocumentCommitOptions) => CanvasDocumentCommitResult | null;
    onWarning?: (message: string) => void;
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
    commitProjectPatch,
    onWarning,
}: UseCanvasClipboardOptions) {
    const clipboardRef = useRef<CanvasClipboard | null>(null);

    const copyNodesToClipboard = useCallback(
        (targetIds?: ReadonlySet<string>): boolean => {
            const ids = targetIds && targetIds.size ? new Set(targetIds) : new Set(selectedNodeIdsRef.current);
            if (!ids.size) return false;
            if (canvasClipboardSelectionSize(nodesRef.current, connectionsRef.current, ids) > CANVAS_CLIPBOARD_MAX_ITEMS) {
                onWarning?.(`选中的节点与连线超过 ${CANVAS_CLIPBOARD_MAX_ITEMS} 条，请拆小选区后再复制`);
                return false;
            }
            const token = nanoid();
            const clipboard = buildCanvasClipboard(nodesRef.current, connectionsRef.current, ids, token);
            if (!clipboard) return false;
            clipboardRef.current = clipboard;
            void saveCanvasClipboard(clipboard).catch(() => onWarning?.("剪贴板内容无法本地保存，刷新后可能无法粘贴"));
            return true;
        },
        [connectionsRef, nodesRef, onWarning, selectedNodeIdsRef],
    );

    const copySelectedNodes = useCallback(
        (event: ClipboardEvent) => {
            if (!selectedNodeIdsRef.current.size || !event.clipboardData) return;
            if (!copyNodesToClipboard(selectedNodeIdsRef.current) || !clipboardRef.current) return;
            event.clipboardData.setData(CANVAS_CLIPBOARD_TYPE, clipboardRef.current.token);
            event.preventDefault();
        },
        [copyNodesToClipboard, selectedNodeIdsRef],
    );

    const applyClipboard = useCallback(
        (clipboard: CanvasClipboard) => {
            if (!clipboard?.nodes.length) return false;
            if (clipboard.nodes.length + clipboard.connections.length > CANVAS_CLIPBOARD_MAX_ITEMS) {
                onWarning?.(`待粘贴内容超过 ${CANVAS_CLIPBOARD_MAX_ITEMS} 条，请拆小选区后重试`);
                return false;
            }
            const center = getCanvasCenter();
            const { pastedNodes, nextConnections, unresolvedReferences } = buildPastedCanvasNodes(clipboard, center);
            if (!pastedNodes.length) {
                if (unresolvedReferences.length) onWarning?.(unresolvedReferences[0]);
                return false;
            }
            // 节点与连线一次原子提交并生成单个撤销记录，避免半粘贴状态。
            const committed = commitProjectPatch(
                { nodes: [...nodesRef.current, ...pastedNodes], connections: [...connectionsRef.current, ...nextConnections] },
                { origin: { kind: "local-structure", entry: "other", label: "粘贴节点" } },
            );
            if (!committed) return false;
            setSelectedNodeIds(new Set(pastedNodes.map((node) => node.id)));
            setSelectedConnectionId(null);
            setContextMenu(null);
            setDialogNodeId(pastedNodes[0]?.type === CanvasNodeType.Group ? null : pastedNodes[0]?.id || null);
            if (unresolvedReferences.length) {
                const shown = unresolvedReferences.slice(0, 3).join("；");
                onWarning?.(`部分引用无法恢复：${shown}${unresolvedReferences.length > 3 ? ` 等 ${unresolvedReferences.length} 项` : ""}`);
            }
            return true;
        },
        [commitProjectPatch, connectionsRef, getCanvasCenter, nodesRef, onWarning, setContextMenu, setDialogNodeId, setSelectedConnectionId, setSelectedNodeIds],
    );

    const pasteCopiedNodes = useCallback(
        (token?: string) => {
            const inMemory = clipboardRef.current;
            if (token && inMemory?.token !== token) {
                // 跨标签/刷新后的持久复制包按账号 scope 与过期时间恢复；不静默回退到系统内容。
                void (async () => {
                    try {
                        const stored = await loadCanvasClipboard(token);
                        if (!stored) {
                            onWarning?.("剪贴板内容已过期、不属于当前账号或已被系统内容替换");
                            return;
                        }
                        clipboardRef.current = stored;
                        applyClipboard(stored);
                    } catch {
                        onWarning?.("读取本地剪贴板失败，请重新复制");
                    }
                })();
                return true;
            }
            if (!inMemory) return false;
            return applyClipboard(inMemory);
        },
        [applyClipboard, onWarning],
    );

    return { clipboardRef, copyNodesToClipboard, copySelectedNodes, pasteCopiedNodes };
}
