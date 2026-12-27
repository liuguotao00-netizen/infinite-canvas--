import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";

export const GROUP_PADDING = 24;

export type CanvasGroupDropIndex = {
    groups: CanvasNodeData[];
};

/** 拖动开始时一次性构建分组索引，避免每次鼠标事件全量扫描节点。 */
export function buildCanvasGroupDropIndex(nodes: CanvasNodeData[]): CanvasGroupDropIndex {
    return {
        groups: nodes.filter((node) => node.type === CanvasNodeType.Group).reverse(),
    };
}

export function findGroupDropTargetFromIndex(
    index: CanvasGroupDropIndex | null,
    draggedNodes: CanvasNodeData[],
    movedIds: ReadonlySet<string>,
    offset: Position,
): CanvasNodeData | null {
    if (!index || !index.groups.length) return null;
    if (draggedNodes.some((node) => movedIds.has(node.id) && node.type === CanvasNodeType.Group)) return null;
    const movingNodes = draggedNodes.filter((node) => movedIds.has(node.id) && !node.metadata?.locked && node.type !== CanvasNodeType.Group);
    if (!movingNodes.length) return null;
    return index.groups.find((group) => {
        if (movedIds.has(group.id)) return false;
        return movingNodes.some((node) => {
            const centerX = node.position.x + offset.x + node.width / 2;
            const centerY = node.position.y + offset.y + node.height / 2;
            return centerX >= group.position.x && centerX <= group.position.x + group.width && centerY >= group.position.y && centerY <= group.position.y + group.height;
        });
    }) || null;
}

export function getNodeBounds(nodes: CanvasNodeData[]) {
    return nodes.reduce(
        (bounds, node) => ({
            left: Math.min(bounds.left, node.position.x),
            top: Math.min(bounds.top, node.position.y),
            right: Math.max(bounds.right, node.position.x + node.width),
            bottom: Math.max(bounds.bottom, node.position.y + node.height),
        }),
        { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity },
    );
}

export function snapNodesIntoGroup(movedIds: Set<string>, nodes: CanvasNodeData[], group: CanvasNodeData) {
    const movingNodes = nodes.filter((node) => movedIds.has(node.id) && !node.metadata?.locked && node.type !== CanvasNodeType.Group);
    if (!movingNodes.length) return nodes;

    const bounds = getNodeBounds(movingNodes);
    const left = group.position.x + GROUP_PADDING;
    const top = group.position.y + GROUP_PADDING;
    const right = group.position.x + group.width - GROUP_PADDING;
    const bottom = group.position.y + group.height - GROUP_PADDING;
    const dx = bounds.left < left ? left - bounds.left : bounds.right > right ? right - bounds.right : 0;
    const dy = bounds.top < top ? top - bounds.top : bounds.bottom > bottom ? bottom - bounds.bottom : 0;

    return nodes.map((node) => {
        if (node.metadata?.locked || !movedIds.has(node.id) || node.type === CanvasNodeType.Group) return node;
        return {
            ...node,
            position: { x: node.position.x + dx, y: node.position.y + dy },
            metadata: { ...node.metadata, groupId: group.id },
        };
    });
}

export function findContainingGroupId(node: CanvasNodeData, nodes: CanvasNodeData[]) {
    const centerX = node.position.x + node.width / 2;
    const centerY = node.position.y + node.height / 2;
    return [...nodes].reverse().find((group) => group.type === CanvasNodeType.Group && centerX >= group.position.x && centerX <= group.position.x + group.width && centerY >= group.position.y && centerY <= group.position.y + group.height)?.id;
}
