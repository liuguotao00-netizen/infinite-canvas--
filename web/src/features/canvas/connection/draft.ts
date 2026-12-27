import type { CanvasNodeData, ConnectionHandle, Position } from "@/shared/types/canvas";

export type PendingConnectionCreate = { connection: ConnectionHandle; position: Position; quick: boolean };
export type CanvasConnectionDraft = ConnectionHandle & { worldX: number; worldY: number; targetNodeId: string | null };
export type DropPoint = { world: Position; scale: number; body?: string; blocked?: boolean };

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

export function placeConnectedNode(node: CanvasNodeData, source: CanvasNodeData, pending: PendingConnectionCreate) {
    const right = pending.connection.handleType === "source";
    const edge = pending.quick ? {
        x: source.position.x + (right ? source.width + 96 : -96),
        y: source.position.y + source.height / 2,
    } : pending.position;
    return { ...node, position: { x: edge.x - (right ? 0 : node.width), y: edge.y - node.height / 2 } };
}
