import { connectionGeometryBounds, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { getCanvasHiddenNodeIds } from "@/features/canvas/lib/canvas-selection";
import { buildCanvasSpatialIndex, type CanvasSpatialIndexEntry } from "@/features/canvas/lib/canvas-spatial-index";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";

type CanvasIndexedConnection = { connection: CanvasConnection; fromId: string; toId: string };

/**
 * 构建连线空间索引：
 * - 统一跳过全部隐藏节点（折叠批次子节点与折叠分组子节点）关联连线；
 * - 使用 connectionGeometryBounds 精确控制点/折点包络建桶，保证任意跨度反向回连 100% 命中零漏判。
 */
export function buildCanvasConnectionIndex(
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
    style?: CanvasConnectionStyle,
) {
    const nodeById = new Map(nodes.map((node) => [node.id, node]));
    const hiddenIds = getCanvasHiddenNodeIds(nodes);
    const entries: CanvasSpatialIndexEntry<CanvasIndexedConnection>[] = [];
    const connectionIdsByNodeId = new Map<string, Set<string>>();

    for (const connection of connections) {
        if (hiddenIds.has(connection.fromNodeId) || hiddenIds.has(connection.toNodeId)) continue;
        const from = nodeById.get(connection.fromNodeId);
        const to = nodeById.get(connection.toNodeId);
        if (!from || !to) continue;
        const value = { connection, fromId: from.id, toId: to.id };
        entries.push({
            id: connection.id,
            bounds: connectionGeometryBounds(from, to, style),
            value,
        });
        for (const nodeId of new Set([from.id, to.id])) {
            const ids = connectionIdsByNodeId.get(nodeId) || new Set<string>();
            ids.add(connection.id);
            connectionIdsByNodeId.set(nodeId, ids);
        }
    }
    return { index: buildCanvasSpatialIndex(entries), connectionIdsByNodeId, entriesById: new Map(entries.map((entry) => [entry.id, entry.value])) };
}
