import { scopedStorageKey } from "@/shared/lib/user-scope";
import type { CanvasConnection } from "@/shared/types/canvas";

const CANVAS_HIDE_NODE_CONNECTIONS_STORAGE_KEY = "mfncanvas:hide-node-connections";

export function readCanvasHideNodeConnections() {
    if (typeof window === "undefined") return false;
    try {
        return window.localStorage.getItem(scopedStorageKey(CANVAS_HIDE_NODE_CONNECTIONS_STORAGE_KEY)) === "true";
    } catch {
        return false;
    }
}

export function persistCanvasHideNodeConnections(value: boolean) {
    try {
        window.localStorage.setItem(scopedStorageKey(CANVAS_HIDE_NODE_CONNECTIONS_STORAGE_KEY), String(value));
    } catch {
        // 浏览器禁用本地存储时保留当前会话内的选择。
    }
}

/** 隐藏模式只保留当前交互焦点的直接连线，避免看不见但仍能点到的幽灵线。 */
export function filterCanvasDisplayConnections(
    connections: CanvasConnection[],
    options: {
        enabled: boolean;
        hoveredNodeId?: string | null;
        selectedNodeIds?: ReadonlySet<string>;
        activeNodeId?: string | null;
        selectedConnectionId?: string | null;
    },
) {
    if (!options.enabled) return connections;

    const focusedNodeIds = new Set<string>();
    if (options.hoveredNodeId) focusedNodeIds.add(options.hoveredNodeId);
    if (options.activeNodeId) focusedNodeIds.add(options.activeNodeId);
    options.selectedNodeIds?.forEach((nodeId) => focusedNodeIds.add(nodeId));

    return connections.filter(
        (connection) =>
            connection.id === options.selectedConnectionId ||
            focusedNodeIds.has(connection.fromNodeId) ||
            focusedNodeIds.has(connection.toNodeId),
    );
}
