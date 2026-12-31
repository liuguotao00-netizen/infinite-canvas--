import { CanvasNodeType, type CanvasNodeData, type ConnectionHandle, type Position } from "@/shared/types/canvas";
import { isGroupHidingChildren } from "../lib/canvas-stack";

export type PendingConnectionCreate = { connection: ConnectionHandle; position: Position; quick: boolean };
export type CanvasConnectionDraft = ConnectionHandle & { worldX: number; worldY: number; targetNodeId: string | null };
export type DropPoint = { world: Position; scale: number; body?: string; blocked?: boolean };

const CONNECTED_NODE_OVERLAP_PADDING = 12;
const CONNECTED_NODE_STEP_Y = 24;
const CONNECTED_NODE_MAX_STEPS = 12;

/** 先定最上层命中再校验。DOM 遮挡和非法节点都不能向下穿透，锚点半径按屏幕像素换算。 */
export function hitConnection(nodes: CanvasNodeData[], handle: ConnectionHandle, point: DropPoint) {
    if (point.blocked) return { reason: "请在画布内放开连线" };
    if (point.body) return { id: point.body };
    const { x, y } = point.world;
    let nearest = 56 / Math.max(point.scale, 0.05);
    let id: string | undefined;
    for (let i = nodes.length - 1; i >= 0; i--) {
        const node = nodes[i];
        const dx = x - node.position.x, dy = y - node.position.y;
        if (dx >= 0 && dx <= node.width && dy >= 0 && dy <= node.height) return { id: node.id };
        if (node.id === handle.nodeId) continue;
        const distance = Math.hypot(dx - (handle.handleType === "target" ? node.width : 0), dy - node.height / 2);
        if (distance < nearest || (!id && distance === nearest)) {
            nearest = distance;
            id = node.id;
        }
    }
    return { id };
}

function visiblePlacementObstacles(existingNodes: readonly CanvasNodeData[], selfId: string): CanvasNodeData[] {
    const collapsedBatchRoots = new Set<string>();
    const collapsedGroups = new Set<string>();
    for (const item of existingNodes) {
        if (item.metadata?.isBatchRoot && !item.metadata.imageBatchExpanded) collapsedBatchRoots.add(item.id);
        if (isGroupHidingChildren(item)) collapsedGroups.add(item.id);
    }
    return existingNodes.filter((item) => {
        if (item.id === selfId || item.type === CanvasNodeType.Group) return false;
        if (item.metadata?.batchRootId && collapsedBatchRoots.has(item.metadata.batchRootId)) return false;
        if (item.metadata?.groupId && collapsedGroups.has(item.metadata.groupId)) return false;
        return true;
    });
}

function findOverlapBottom(
    x: number,
    y: number,
    width: number,
    height: number,
    obstacles: readonly CanvasNodeData[],
): number | null {
    let maxBottom: number | null = null;
    for (const item of obstacles) {
        const intersects =
            x < item.position.x + item.width + CONNECTED_NODE_OVERLAP_PADDING &&
            x + width + CONNECTED_NODE_OVERLAP_PADDING > item.position.x &&
            y < item.position.y + item.height + CONNECTED_NODE_OVERLAP_PADDING &&
            y + height + CONNECTED_NODE_OVERLAP_PADDING > item.position.y;
        if (!intersects) continue;
        const bottom = item.position.y + item.height;
        if (maxBottom === null || bottom > maxBottom) maxBottom = bottom;
    }
    return maxBottom;
}

/**
 * 贴边落点 + 防重叠垂直顺排：
 * - 保留原左/右贴边坐标；
 * - 若传入 existingNodes 且落点与非 Group 可见节点（含 12px 边距）重叠，沿垂直向下以 24px 步长顺排
 *   （遇高节点时直接跨过障碍底边 + 12px 边距），最多探测 12 步寻找无重叠空位。
 */
export function placeConnectedNode(
    node: CanvasNodeData,
    source: CanvasNodeData,
    pending: PendingConnectionCreate,
    existingNodes?: readonly CanvasNodeData[],
) {
    const right = pending.connection.handleType === "source";
    const edge = pending.quick ? {
        x: source.position.x + (right ? source.width + 96 : -96),
        y: source.position.y + source.height / 2,
    } : pending.position;
    const x = edge.x - (right ? 0 : node.width);
    let y = edge.y - node.height / 2;
    if (existingNodes?.length) {
        const obstacles = visiblePlacementObstacles(existingNodes, node.id);
        for (let step = 0; step < CONNECTED_NODE_MAX_STEPS; step += 1) {
            const overlapBottom = findOverlapBottom(x, y, node.width, node.height, obstacles);
            if (overlapBottom === null) break;
            y = Math.max(y + CONNECTED_NODE_STEP_Y, overlapBottom + CONNECTED_NODE_OVERLAP_PADDING);
        }
    }
    return { ...node, position: { x, y } };
}
