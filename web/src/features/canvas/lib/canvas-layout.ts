import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { canvasNodeBounds } from "@/features/canvas/lib/canvas-spatial-index";



export type CanvasLayoutMode = "row" | "column" | "grid";
export type CanvasAlignmentMode = "left" | "centerX" | "right" | "top" | "centerY" | "bottom" | "distributeX" | "distributeY";
type CanvasLayoutLane = "text" | "image" | "video" | "audio";

const FLOW_COLUMN_GAP = 120;
// 节点标题挂在节点上方约 24px，行距必须大于它，否则上一行底部会压住下一行标题。
const FLOW_ROW_GAP = 48;
const LANE_GAP = 96;
const GRID_NODE_GAP = 48;
const LANE_MAX_COLUMNS = 6;
const BLOCK_GAP = 160;
const OBSTACLE_GAP = 64;
const DEFAULT_NODE_WIDTH = 340;
const DEFAULT_NODE_HEIGHT = 240;
const MAX_VALID_COORD_ABS = 1_000_000;
const LANE_ORDER: CanvasLayoutLane[] = ["text", "image", "video", "audio"];

function finiteCoord(value: number): number {
    return Number.isFinite(value) && Math.abs(value) <= MAX_VALID_COORD_ABS ? value : 0;
}

function finiteSize(value: number, fallback: number): number {
    return Number.isFinite(value) && value > 0 && value <= MAX_VALID_COORD_ABS ? value : fallback;
}

/** 入口几何归一化：防御 NaN/Infinity 坐标及非正宽高，与后端 canvaslayout.Node.normalized 严格一致。 */
function sanitizeLayoutNode(node: CanvasNodeData): CanvasNodeData {
    const x = finiteCoord(node.position?.x);
    const y = finiteCoord(node.position?.y);
    const width = finiteSize(node.width, DEFAULT_NODE_WIDTH);
    const height = finiteSize(node.height, DEFAULT_NODE_HEIGHT);
    if (node.position?.x === x && node.position?.y === y && node.width === width && node.height === height) {
        return node;
    }
    return {
        ...node,
        position: { x, y },
        width,
        height,
    };
}

export function layoutCanvasNodes(nodes: CanvasNodeData[], mode: CanvasLayoutMode) {
    if (!nodes.length) return new Map<string, Position>();
    const sorted = nodes.map(sanitizeLayoutNode).sort((a, b) => a.position.y - b.position.y || a.position.x - b.position.x);
    const left = Math.min(...sorted.map((node) => node.position.x));
    const top = Math.min(...sorted.map((node) => node.position.y));
    const gap = 32;
    const result = new Map<string, Position>();

    if (mode === "row") {
        let x = left;
        sorted.forEach((node) => {
            result.set(node.id, { x, y: top });
            x += node.width + gap;
        });
        return result;
    }

    if (mode === "column") {
        let y = top;
        sorted.forEach((node) => {
            result.set(node.id, { x: left, y });
            y += node.height + gap;
        });
        return result;
    }

    const columns = Math.ceil(Math.sqrt(sorted.length));
    const cellWidth = Math.max(...sorted.map((node) => node.width)) + gap;
    const cellHeight = Math.max(...sorted.map((node) => node.height)) + gap;
    sorted.forEach((node, index) => result.set(node.id, { x: left + (index % columns) * cellWidth, y: top + Math.floor(index / columns) * cellHeight }));
    return result;
}

type LayoutBlock = { positions: Map<string, Position>; width: number; height: number; anchor: Position };
type LayoutRect = { left: number; top: number; right: number; bottom: number };

function byOriginalPosition(a: CanvasNodeData, b: CanvasNodeData) {
    if (a.position.y !== b.position.y) return a.position.y - b.position.y;
    if (a.position.x !== b.position.x) return a.position.x - b.position.x;
    return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
}

function layoutOrigin(nodes: CanvasNodeData[]): Position {
    return { x: Math.min(...nodes.map((node) => node.position.x)), y: Math.min(...nodes.map((node) => node.position.y)) };
}

/** 无连线节点：按文本、图片、视频、音频分泳道，泳道内按实际宽高逐行排布，避免统一网格的大片留白。 */
function layoutMediaLaneBlock(nodes: CanvasNodeData[]): LayoutBlock {
    const positions = new Map<string, Position>();
    let top = 0;
    let width = 0;
    LANE_ORDER.forEach((lane) => {
        const laneNodes = nodes.filter((node) => canvasLayoutLane(node) === lane).sort(byOriginalPosition);
        if (!laneNodes.length) return;
        const columns = Math.min(LANE_MAX_COLUMNS, Math.max(1, Math.ceil(Math.sqrt(laneNodes.length))));
        for (let start = 0; start < laneNodes.length; start += columns) {
            const row = laneNodes.slice(start, start + columns);
            let x = 0;
            row.forEach((node) => {
                positions.set(node.id, { x, y: top });
                x += node.width + GRID_NODE_GAP;
            });
            width = Math.max(width, x - GRID_NODE_GAP);
            top += Math.max(...row.map((node) => node.height)) + GRID_NODE_GAP;
        }
        top += LANE_GAP - GRID_NODE_GAP;
    });
    return { positions, width, height: Math.max(0, top - LANE_GAP), anchor: layoutOrigin(nodes) };
}

/**
 * 单个连通分量的分层布局：DFS 断环 → 最长路径分层（依赖从左到右）→ 重心法排序减少交叉 →
 * 子节点纵向对齐到父节点中心。同列节点按顺序向下推开，列宽取本列最宽节点，因此块内不会重叠。
 */
function layoutGraphBlock(nodes: CanvasNodeData[], edges: Array<[string, string]>): LayoutBlock {
    const byId = new Map(nodes.map((node) => [node.id, node]));
    const ordered = [...nodes].sort(byOriginalPosition);
    const outbound = new Map(nodes.map((node) => [node.id, [] as string[]]));
    edges.forEach(([from, to]) => outbound.get(from)!.push(to));

    const dagOut = new Map(nodes.map((node) => [node.id, [] as string[]]));
    const dagIn = new Map(nodes.map((node) => [node.id, [] as string[]]));
    const state = new Map<string, 1 | 2>();
    const visit = (id: string) => {
        state.set(id, 1);
        for (const target of outbound.get(id)!) {
            if (state.get(target) === 1) continue; // 回边：只断开这一条，环上其他依赖仍保留方向
            dagOut.get(id)!.push(target);
            dagIn.get(target)!.push(id);
            if (!state.has(target)) visit(target);
        }
        state.set(id, 2);
    };
    ordered
        .filter((node) => !edges.some(([, to]) => to === node.id))
        .forEach((node) => {
            if (!state.has(node.id)) visit(node.id);
        });
    ordered.forEach((node) => {
        if (!state.has(node.id)) visit(node.id);
    });

    const layerById = new Map<string, number>();
    const pending = new Map(nodes.map((node) => [node.id, dagIn.get(node.id)!.length]));
    const queue = ordered.filter((node) => !pending.get(node.id)).map((node) => node.id);
    queue.forEach((id) => layerById.set(id, 0));
    while (queue.length) {
        const id = queue.shift()!;
        for (const target of dagOut.get(id)!) {
            layerById.set(target, Math.max(layerById.get(target) ?? 0, layerById.get(id)! + 1));
            pending.set(target, pending.get(target)! - 1);
            if (!pending.get(target)) queue.push(target);
        }
    }

    const layerCount = Math.max(...layerById.values()) + 1;
    const layers: string[][] = Array.from({ length: layerCount }, () => []);
    ordered.forEach((node) => layers[layerById.get(node.id) ?? 0]!.push(node.id));

    const indexInLayer = new Map<string, number>();
    const reindex = (layer: string[]) => layer.forEach((id, index) => indexInLayer.set(id, index));
    layers.forEach(reindex);
    const sortByBarycenter = (layer: string[], neighbors: Map<string, string[]>) => {
        const score = new Map(
            layer.map((id) => {
                const linked = neighbors.get(id)!;
                return [id, linked.length ? linked.reduce((sum, other) => sum + indexInLayer.get(other)!, 0) / linked.length : indexInLayer.get(id)!];
            }),
        );
        layer.sort((a, b) => score.get(a)! - score.get(b)! || indexInLayer.get(a)! - indexInLayer.get(b)!);
        reindex(layer);
    };
    for (let sweep = 0; sweep < 4; sweep += 1) {
        for (let layer = 1; layer < layerCount; layer += 1) sortByBarycenter(layers[layer]!, dagIn);
        for (let layer = layerCount - 2; layer >= 0; layer -= 1) sortByBarycenter(layers[layer]!, dagOut);
    }

    const positions = new Map<string, Position>();
    let columnX = 0;
    layers.forEach((layer) => {
        let previousBottom = Number.NEGATIVE_INFINITY;
        layer.forEach((id) => {
            const node = byId.get(id)!;
            const parents = dagIn.get(id)!.filter((parent) => positions.has(parent));
            const desiredTop = parents.length ? parents.reduce((sum, parent) => sum + positions.get(parent)!.y + byId.get(parent)!.height / 2, 0) / parents.length - node.height / 2 : Number.isFinite(previousBottom) ? previousBottom + FLOW_ROW_GAP : 0;
            const y = Math.max(desiredTop, previousBottom + FLOW_ROW_GAP);
            positions.set(id, { x: columnX, y });
            previousBottom = y + node.height;
        });
        columnX += Math.max(...layer.map((id) => byId.get(id)!.width)) + FLOW_COLUMN_GAP;
    });

    const minY = Math.min(...[...positions.values()].map((position) => position.y));
    let height = 0;
    positions.forEach((position, id) => {
        position.y -= minY;
        height = Math.max(height, position.y + byId.get(id)!.height);
    });
    return { positions, width: columnX - FLOW_COLUMN_GAP, height, anchor: layoutOrigin(nodes) };
}

function rectsOverlap(a: LayoutRect, b: LayoutRect, gap: number) {
    return a.left < b.right + gap && b.left < a.right + gap && a.top < b.bottom + gap && b.top < a.bottom + gap;
}

/** 把各布局块按行装箱到原选区左上角；与固定节点（锁定、含锁定子节点的框架、选区外节点）冲突时向右或向下避让。 */
function packLayoutBlocks(blocks: LayoutBlock[], origin: Position, obstacles: LayoutRect[]) {
    const result = new Map<string, Position>();
    if (!blocks.length) return result;
    const totalArea = blocks.reduce((sum, block) => sum + (block.width + BLOCK_GAP) * (block.height + BLOCK_GAP), 0);
    const rowWidth = Math.max(...blocks.map((block) => block.width), Math.sqrt(totalArea) * 1.6);
    const rowRight = origin.x + rowWidth;
    const placed = obstacles.map((rect) => ({ rect, gap: OBSTACLE_GAP }));
    let x = origin.x;
    let y = origin.y;
    let rowBottom = origin.y;

    blocks.forEach((block) => {
        if (x > origin.x && x + block.width > rowRight) {
            x = origin.x;
            y = rowBottom + BLOCK_GAP;
        }
        for (let guard = 0; guard < 10_000; guard += 1) {
            const rect = { left: x, top: y, right: x + block.width, bottom: y + block.height };
            const hit = placed.find((item) => rectsOverlap(rect, item.rect, item.gap));
            if (!hit) break;
            const nextX = hit.rect.right + hit.gap;
            if (nextX + block.width <= rowRight) {
                x = nextX;
            } else {
                x = origin.x;
                y = hit.rect.bottom + hit.gap;
            }
        }
        block.positions.forEach((position, id) => result.set(id, { x: x + position.x, y: y + position.y }));
        placed.push({ rect: { left: x, top: y, right: x + block.width, bottom: y + block.height }, gap: BLOCK_GAP });
        rowBottom = Math.max(rowBottom, y + block.height);
        x += block.width + BLOCK_GAP;
    });
    return result;
}

function layoutCanvasGraph(nodes: CanvasNodeData[], connections: CanvasConnection[], obstacles: LayoutRect[]) {
    if (!nodes.length) return new Map<string, Position>();
    const ids = new Set(nodes.map((node) => node.id));
    const edgeKeys = new Set<string>();
    const edges: Array<[string, string]> = [];
    connections.forEach(({ fromNodeId, toNodeId }) => {
        const key = `${fromNodeId}\u0000${toNodeId}`;
        if (fromNodeId === toNodeId || !ids.has(fromNodeId) || !ids.has(toNodeId) || edgeKeys.has(key)) return;
        edgeKeys.add(key);
        edges.push([fromNodeId, toNodeId]);
    });

    const parent = new Map(nodes.map((node) => [node.id, node.id]));
    const find = (id: string): string => {
        let root = id;
        while (parent.get(root) !== root) root = parent.get(root)!;
        parent.set(id, root);
        return root;
    };
    edges.forEach(([from, to]) => parent.set(find(from), find(to)));

    const components = new Map<string, CanvasNodeData[]>();
    nodes.forEach((node) => {
        const root = find(node.id);
        components.set(root, [...(components.get(root) || []), node]);
    });
    const graphBlocks: LayoutBlock[] = [];
    const looseNodes: CanvasNodeData[] = [];
    components.forEach((members) => {
        if (members.length === 1) {
            looseNodes.push(members[0]!);
            return;
        }
        const memberIds = new Set(members.map((node) => node.id));
        graphBlocks.push(
            layoutGraphBlock(
                members,
                edges.filter(([from]) => memberIds.has(from)),
            ),
        );
    });
    graphBlocks.sort((a, b) => a.anchor.y - b.anchor.y || a.anchor.x - b.anchor.x);
    const blocks = looseNodes.length ? [...graphBlocks, layoutMediaLaneBlock(looseNodes)] : graphBlocks;
    return packLayoutBlocks(blocks, layoutOrigin(nodes), obstacles);
}

/** 按连线整理：有连线的连通分量分层排布，孤立节点按媒体泳道收拢。 */




/**
 * P2-7：与后端 internal/shared/canvaslayout/flow.go 1:1 对齐的跨组边投影：
 * 当连线端点指向某个分组内部子节点且该父组本身处于当前候选集合时，将端点提升映射为对应父组 ID，
 * 使跨组派生分镜/套图保持紧贴源分组右侧排版，不再被误判为孤立节点。
 */
function projectCrossGroupEdges(
    byId: ReadonlyMap<string, CanvasNodeData>,
    candidateIds: ReadonlySet<string>,
    connections: readonly CanvasConnection[],
): CanvasConnection[] {
    if (!connections.length) return [];
    const resolveEndpoint = (id: string): string => {
        if (candidateIds.has(id)) return id;
        const node = byId.get(id);
        const groupId = node?.metadata?.groupId;
        if (groupId && candidateIds.has(groupId)) return groupId;
        return id;
    };
    const projected: CanvasConnection[] = [];
    for (const conn of connections) {
        const fromNodeId = resolveEndpoint(conn.fromNodeId);
        const toNodeId = resolveEndpoint(conn.toNodeId);
        if (fromNodeId === toNodeId || !candidateIds.has(fromNodeId) || !candidateIds.has(toNodeId)) continue;
        projected.push(
            fromNodeId === conn.fromNodeId && toNodeId === conn.toNodeId
                ? conn
                : { ...conn, fromNodeId, toNodeId },
        );
    }
    return projected;
}

/**
 * 统一的障碍避让与分组跟随排布核心（与后端 internal/shared/canvaslayout/layout.go 1:1 对齐）：
 * - 锁定节点以及包含任意锁定子节点的 Group 整体固定原地并作为避让障碍；
 * - 不含锁定子节点的自由 Group 允许随图/泳道规则参与排布，其未锁定且未显式参与排布的子节点同步跟随平移；
 * - `obstacles` 中的未选中节点、固定节点与固定 Group 均按 OBSTACLE_GAP=64 参与碰撞避让；
 * - 可移动候选节点少于 2 个时返回空 Map，不做无意义位移。
 */
function layoutCanvasWithObstacles(nodes: CanvasNodeData[], connections: CanvasConnection[], obstacles: CanvasNodeData[] = []) {
    if (!nodes.length) return new Map<string, Position>();
    const normalizedNodes = nodes.map(sanitizeLayoutNode);
    const normalizedObstacles = obstacles.map(sanitizeLayoutNode);

    const byId = new Map<string, CanvasNodeData>();
    const allNodes: CanvasNodeData[] = [];
    for (const node of [...normalizedNodes, ...normalizedObstacles]) {
        if (byId.has(node.id)) continue;
        byId.set(node.id, node);
        allNodes.push(node);
    }

    // 若某分组内包含任意锁定子节点，该分组整体固定为不可移动障碍物，防止平移导致锁定子节点脱组或压盖。
    const groupsWithLockedChild = new Set<string>();
    for (const node of allNodes) {
        const groupId = node.metadata?.groupId;
        if (groupId && node.metadata?.locked) {
            groupsWithLockedChild.add(groupId);
        }
    }

    // 若本次输入本身已包含父分组（如全画布整理），组内子节点归属父分组统一调度（自由组随动、锁定组不动），不拆散独立排布。
    const inputGroupIds = new Set(normalizedNodes.filter((node) => node.type === CanvasNodeType.Group).map((node) => node.id));
    const candidates: CanvasNodeData[] = [];
    const candidateIds = new Set<string>();
    for (const node of normalizedNodes) {
        if (candidateIds.has(node.id)) continue;
        if (node.metadata?.locked) continue;
        if (node.type === CanvasNodeType.Group && groupsWithLockedChild.has(node.id)) continue;
        const groupId = node.metadata?.groupId;
        if (groupId && inputGroupIds.has(groupId)) continue;
        candidates.push(node);
        candidateIds.add(node.id);
    }

    if (candidates.length < 2) return new Map<string, Position>();

    // 若仅整理某组内部子节点，父组外框不作为障碍物挡住自身子节点。
    const candidateParentGroups = new Set<string>();
    for (const node of candidates) {
        const groupId = node.metadata?.groupId;
        if (groupId) candidateParentGroups.add(groupId);
    }

    const obstacleRects: LayoutRect[] = [];
    for (const node of allNodes) {
        if (candidateIds.has(node.id) || node.metadata?.isBatchRoot) continue;
        const groupId = node.metadata?.groupId;
        // 随自由父组同步平移的子节点不作为障碍物。
        if (groupId && candidateIds.has(groupId)) continue;
        // 整理组内子节点时，其父组外框不作为障碍物。
        if (node.type === CanvasNodeType.Group && candidateParentGroups.has(node.id)) continue;
        // 非目标顶层节点的普通未锁定组内子节点不重复计入障碍物（已由父组外框覆盖）。
        if (groupId && !node.metadata?.locked && byId.has(groupId)) continue;
        obstacleRects.push(canvasNodeBounds(node));
    }

    const positions = layoutCanvasGraph(candidates, projectCrossGroupEdges(byId, candidateIds, connections), obstacleRects);

    // 自由分组发生位移时，其未锁定且未显式参与排布的子节点同步跟随平移。
    for (const group of candidates) {
        if (group.type !== CanvasNodeType.Group) continue;
        const targetPos = positions.get(group.id);
        if (!targetPos) continue;
        const offsetX = targetPos.x - group.position.x;
        const offsetY = targetPos.y - group.position.y;
        for (const node of allNodes) {
            if (node.metadata?.groupId !== group.id || node.metadata?.locked) continue;
            if (positions.has(node.id)) continue;
            positions.set(node.id, { x: node.position.x + offsetX, y: node.position.y + offsetY });
        }
    }

    return positions;
}

/**
 * 自动整理：`obstacles` 是不参与整理但仍可见的节点，结果会绕开它们。
 * 与后端 `canvaslayout.Arrange(ModeAuto)` 对齐：仅固定锁定节点及含锁定子节点的 Group，允许自由 Group 随规则排布并带动未锁定子节点同步平移。
 */
export function layoutCanvasAuto(nodes: CanvasNodeData[], connections: CanvasConnection[], obstacles: CanvasNodeData[] = []) {
    return layoutCanvasWithObstacles(nodes, connections, obstacles);
}

/**
 * 按连线流式整理：有连线的连通分量分层排布，孤立节点按媒体泳道收拢。
 * 与后端 `canvaslayout.Arrange(ModeFlow)` 对齐：传入真实未选中/固定节点作为障碍物进行避让。
 */
export function layoutCanvasFlow(nodes: CanvasNodeData[], connections: CanvasConnection[], obstacles: CanvasNodeData[] = []) {
    return layoutCanvasWithObstacles(nodes, connections, obstacles);
}

const CANVAS_SPREAD_SCALE = 1.4;
const CANVAS_SPREAD_MIN_GAP = 56;

/** 保持选区里节点的相对占位，只把彼此间距拉开，并钉回原选区左上角。 */
export function spreadCanvasNodes(nodes: CanvasNodeData[], options?: { scale?: number; minGap?: number }) {
    const result = new Map<string, Position>();
    if (nodes.length < 2) return result;
    const normalizedNodes = nodes.map(sanitizeLayoutNode);
    const scale = options?.scale !== undefined && Number.isFinite(options.scale) ? options.scale : CANVAS_SPREAD_SCALE;
    const minGap = options?.minGap !== undefined && Number.isFinite(options.minGap) ? options.minGap : CANVAS_SPREAD_MIN_GAP;
    const originX = Math.min(...normalizedNodes.map((node) => node.position.x));
    const originY = Math.min(...normalizedNodes.map((node) => node.position.y));
    const items = normalizedNodes.map((node) => ({
        id: node.id,
        width: node.width,
        height: node.height,
        x: originX + (node.position.x - originX) * scale,
        y: originY + (node.position.y - originY) * scale,
    }));

    for (let pass = 0; pass < 12; pass++) {
        let moved = false;
        for (let i = 0; i < items.length; i++) {
            for (let j = i + 1; j < items.length; j++) {
                const first = items[i]!;
                const second = items[j]!;
                const overlapX = Math.min(first.x + first.width + minGap, second.x + second.width + minGap) - Math.max(first.x, second.x);
                const overlapY = Math.min(first.y + first.height + minGap, second.y + second.height + minGap) - Math.max(first.y, second.y);
                if (overlapX <= 0 || overlapY <= 0) continue;
                const centerDx = first.x + first.width / 2 - (second.x + second.width / 2);
                const centerDy = first.y + first.height / 2 - (second.y + second.height / 2);
                if (Math.abs(centerDx) >= Math.abs(centerDy)) {
                    const direction = centerDx === 0 ? (first.id < second.id ? 1 : -1) : centerDx > 0 ? 1 : -1;
                    const push = overlapX / 2;
                    first.x += direction * push;
                    second.x -= direction * push;
                } else {
                    const direction = centerDy === 0 ? (first.id < second.id ? 1 : -1) : centerDy > 0 ? 1 : -1;
                    const push = overlapY / 2;
                    first.y += direction * push;
                    second.y -= direction * push;
                }
                moved = true;
            }
        }
        if (!moved) break;
    }

    const nextOriginX = Math.min(...items.map((item) => item.x));
    const nextOriginY = Math.min(...items.map((item) => item.y));
    const deltaX = originX - nextOriginX;
    const deltaY = originY - nextOriginY;
    items.forEach((item, index) => result.set(item.id, { x: item.x + deltaX, y: item.y + deltaY }));
    return result;
}

export function alignCanvasNodes(nodes: CanvasNodeData[], mode: CanvasAlignmentMode) {
    const result = new Map<string, Position>();
    if (nodes.length < 2) return result;
    const normalizedNodes = nodes.map(sanitizeLayoutNode);
    const left = Math.min(...normalizedNodes.map((node) => node.position.x));
    const top = Math.min(...normalizedNodes.map((node) => node.position.y));
    const right = Math.max(...normalizedNodes.map((node) => node.position.x + node.width));
    const bottom = Math.max(...normalizedNodes.map((node) => node.position.y + node.height));
    const centerX = (left + right) / 2;
    const centerY = (top + bottom) / 2;

    if (mode === "distributeX") {
        const sorted = [...normalizedNodes].sort((a, b) => a.position.x - b.position.x);
        const totalWidth = sorted.reduce((sum, node) => sum + node.width, 0);
        const gap = (right - left - totalWidth) / Math.max(1, sorted.length - 1);
        let x = left;
        sorted.forEach((node) => {
            result.set(node.id, { x, y: node.position.y });
            x += node.width + gap;
        });
        return result;
    }

    if (mode === "distributeY") {
        const sorted = [...normalizedNodes].sort((a, b) => a.position.y - b.position.y);
        const totalHeight = sorted.reduce((sum, node) => sum + node.height, 0);
        const gap = (bottom - top - totalHeight) / Math.max(1, sorted.length - 1);
        let y = top;
        sorted.forEach((node) => {
            result.set(node.id, { x: node.position.x, y });
            y += node.height + gap;
        });
        return result;
    }

    normalizedNodes.forEach((node) => {
        const x = mode === "left" ? left : mode === "centerX" ? centerX - node.width / 2 : mode === "right" ? right - node.width : node.position.x;
        const y = mode === "top" ? top : mode === "centerY" ? centerY - node.height / 2 : mode === "bottom" ? bottom - node.height : node.position.y;
        result.set(node.id, { x, y });
    });
    return result;
}

function canvasLayoutLane(node: CanvasNodeData): CanvasLayoutLane {
    if (node.type === CanvasNodeType.Video) return "video";
    if (node.type === CanvasNodeType.Audio) return "audio";
    if (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama) return "image";
    return "text";
}




