import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";

/** 堆叠最少与最多容纳节点数（对齐 TapNow Stack 约束）。 */
export const STACK_MIN_COUNT = 2;
export const STACK_MAX_COUNT = 50;
const STACK_FALLBACK_SIZE = { width: 280, height: 280 } as const;

/** 判断节点是否为堆叠容器（复用 Group + metadata.groupKind === "stack"）。 */
export function isStackGroupNode(node: CanvasNodeData | undefined | null): boolean {
    return Boolean(node && node.type === CanvasNodeType.Group && node.metadata?.groupKind === "stack");
}

/** 判断节点是否为普通区域画框分组（非堆叠的 Group）。 */
export function isFrameGroupNode(node: CanvasNodeData | undefined | null): boolean {
    return Boolean(node && node.type === CanvasNodeType.Group && node.metadata?.groupKind !== "stack");
}

/**
 * 判断分组节点当前是否隐藏其子节点：
 * - 普通分组（frame）在 collapsed=true 时隐藏成员；
 * - 堆叠（stack）在画布态始终隐藏成员（双击通过聚焦浮层展开查看）。
 */
export function isGroupHidingChildren(node: CanvasNodeData | undefined | null): boolean {
    if (!node || node.type !== CanvasNodeType.Group) return false;
    return node.metadata?.groupKind === "stack" || Boolean(node.metadata?.collapsed);
}

/** 查找指定节点所属的堆叠容器（若未在任何堆叠内返回 null）。 */
export function findOwnerStack(nodes: readonly CanvasNodeData[], nodeId: string): CanvasNodeData | null {
    const target = nodes.find((n) => n.id === nodeId);
    const gid = target?.metadata?.groupId;
    if (!gid) return null;
    const owner = nodes.find((n) => n.id === gid && isStackGroupNode(n));
    return owner ?? null;
}

/** 判断节点是否可被收入堆叠（禁止叠套叠/套分组、禁止锁定节点、禁止拆散批次从属子节点）。 */
export function isStackableNode(node: CanvasNodeData | undefined | null, nodes?: readonly CanvasNodeData[]): boolean {
    if (!node) return false;
    if (node.type === CanvasNodeType.Group) return false;
    if (node.metadata?.locked) return false;
    if (node.metadata?.batchRootId && !node.metadata?.isBatchRoot) return false;
    if (nodes && findOwnerStack(nodes, node.id)) return false;
    return true;
}

/** 返回堆叠内全部成员节点（按 stackOrder 升序，缺省回退 y/x 几何序）。 */
export function getStackMembers(nodes: readonly CanvasNodeData[], stackId: string): CanvasNodeData[] {
    if (!stackId) return [];
    const members = nodes.filter((n) => n.type !== CanvasNodeType.Group && n.metadata?.groupId === stackId);
    return members.sort((a, b) => {
        const oa = typeof a.metadata?.stackOrder === "number" ? a.metadata.stackOrder : Number.MAX_SAFE_INTEGER;
        const ob = typeof b.metadata?.stackOrder === "number" ? b.metadata.stackOrder : Number.MAX_SAFE_INTEGER;
        if (oa !== ob) return oa - ob;
        return a.position.y - b.position.y || a.position.x - b.position.x;
    });
}

/** 返回用于画布三层叠卡封面的前 N 张成员（默认前 3 张：0 最前，1 右探，2 左探）。 */
export function getStackCoverMembers(
    nodes: readonly CanvasNodeData[],
    stackId: string,
    limit = 3,
): CanvasNodeData[] {
    return getStackMembers(nodes, stackId).slice(0, Math.max(1, limit));
}

/**
 * 构建堆叠封面的稳定内容指纹：
 * 仅当成员数、封面顺序、封面图/文本摘要或标题变化时变更，避免画布其他节点拖拽触发封面重绘。
 */
export function buildStackCoverKey(
    stack: CanvasNodeData,
    coverMembers: readonly CanvasNodeData[],
    totalCount: number,
): string {
    const parts = coverMembers.map((m) => {
        const meta = m.metadata;
        const mediaSig = meta?.storageKey || meta?.previewContent?.slice(-36) || meta?.content?.slice(0, 32) || "";
        return `${m.id}\u0001${m.type}\u0001${m.title}\u0001${mediaSig}\u0001${Math.round(m.width)}x${Math.round(m.height)}`;
    });
    return `${stack.id}#${totalCount}#${parts.join("\u0002")}`;
}

/**
 * 将目标节点集合中的堆叠容器透明展开为其有序成员列表（自动去重）：
 * 供「加入 Agent 对话」「批量下载」等操作统一调用。
 */
export function expandNodesWithStackMembers(
    allNodes: readonly CanvasNodeData[],
    targets: readonly CanvasNodeData[],
): CanvasNodeData[] {
    const out: CanvasNodeData[] = [];
    const seen = new Set<string>();
    const pushUnique = (node: CanvasNodeData) => {
        if (seen.has(node.id)) return;
        seen.add(node.id);
        out.push(node);
    };
    for (const target of targets) {
        if (isStackGroupNode(target)) {
            for (const member of getStackMembers(allNodes, target.id)) {
                pushUnique(member);
            }
        } else {
            pushUnique(target);
        }
    }
    return out;
}

type CreateStackResult =
    | { ok: true; stackId: string; memberCount: number; nodes: CanvasNodeData[] }
    | { ok: false; reason: string };

/**
 * 将选中的 2~50 个可入叠节点收成一叠：
 * - 容器落在首节点位置并继承首节点尺寸比例；
 * - 成员节点保留原坐标与连线，仅写入 groupId = stack.id 与 stackOrder = 0..n-1。
 */
export function createStackFromSelectionNodes(
    nodes: readonly CanvasNodeData[],
    selectedIds: ReadonlySet<string>,
    createStackId: () => string,
): CreateStackResult {
    const picked = nodes
        .filter((n) => selectedIds.has(n.id) && isStackableNode(n, nodes))
        .sort((a, b) => a.position.y - b.position.y || a.position.x - b.position.x);

    if (picked.length < STACK_MIN_COUNT) {
        return { ok: false, reason: `至少选中 ${STACK_MIN_COUNT} 个可堆叠的普通节点` };
    }
    if (picked.length > STACK_MAX_COUNT) {
        return { ok: false, reason: `单个堆叠最多容纳 ${STACK_MAX_COUNT} 个节点（当前 ${picked.length} 个）` };
    }

    const first = picked[0];
    const stackId = createStackId();
    const orderById = new Map(picked.map((n, index) => [n.id, index]));

    const stackNode: CanvasNodeData = {
        id: stackId,
        type: CanvasNodeType.Group,
        title: "堆叠",
        position: { x: first.position.x, y: first.position.y },
        width: first.width > 0 ? first.width : STACK_FALLBACK_SIZE.width,
        height: first.height > 0 ? first.height : STACK_FALLBACK_SIZE.height,
        metadata: {
            status: "idle",
            groupKind: "stack",
            collapsed: true,
        },
    };

    const nextNodes: CanvasNodeData[] = [
        ...nodes.map((node) => {
            const order = orderById.get(node.id);
            if (order === undefined) return node;
            return {
                ...node,
                metadata: {
                    ...node.metadata,
                    groupId: stackId,
                    stackOrder: order,
                },
            };
        }),
        stackNode,
    ];

    return { ok: true, stackId, memberCount: picked.length, nodes: nextNodes };
}

/** 取消堆叠：移除堆叠容器并清空全部成员的 groupId 与 stackOrder，成员按当前坐标回到画布。 */
export function unstackNodes(
    nodes: readonly CanvasNodeData[],
    stackId: string,
): { nodes: CanvasNodeData[]; releasedIds: string[] } {
    const stack = nodes.find((n) => n.id === stackId && isStackGroupNode(n));
    if (!stack || stack.metadata?.locked) {
        return { nodes: [...nodes], releasedIds: [] };
    }
    const releasedIds: string[] = [];
    const nextNodes = nodes
        .filter((n) => n.id !== stackId)
        .map((node) => {
            if (node.metadata?.groupId !== stackId) return node;
            releasedIds.push(node.id);
            const { groupId: _g, stackOrder: _o, ...restMeta } = node.metadata ?? {};
            return { ...node, metadata: restMeta };
        });
    return { nodes: nextNodes, releasedIds };
}

type AddToStackResult =
    | { ok: true; addedCount: number; nodes: CanvasNodeData[] }
    | { ok: false; reason: string };

/** 将画布上的节点拖入已有堆叠末尾（自动跳过不可入叠或已在叠内的节点，校验总数上限 50）。 */
export function addNodesToStack(
    nodes: readonly CanvasNodeData[],
    stackId: string,
    incomingIds: readonly string[],
): AddToStackResult {
    const stack = nodes.find((n) => n.id === stackId && isStackGroupNode(n));
    if (!stack) return { ok: false, reason: "目标堆叠不存在" };
    if (stack.metadata?.locked) return { ok: false, reason: "目标堆叠已锁定" };

    const existing = getStackMembers(nodes, stackId);
    const existingIds = new Set(existing.map((n) => n.id));
    const incomingSet = new Set(incomingIds);
    const toAdd = nodes.filter(
        (n) => incomingSet.has(n.id) && n.id !== stackId && !existingIds.has(n.id) && isStackableNode(n, nodes),
    );
    if (!toAdd.length) return { ok: false, reason: "没有可放入堆叠的节点" };
    if (existing.length + toAdd.length > STACK_MAX_COUNT) {
        return { ok: false, reason: `单个堆叠最多容纳 ${STACK_MAX_COUNT} 个节点` };
    }

    const baseOrder = existing.reduce((max, n) => Math.max(max, typeof n.metadata?.stackOrder === "number" ? n.metadata.stackOrder : -1), -1) + 1;
    const addOrderById = new Map(toAdd.map((n, index) => [n.id, baseOrder + index]));

    const nextNodes = nodes.map((node) => {
        const nextOrder = addOrderById.get(node.id);
        if (nextOrder === undefined) return node;
        return {
            ...node,
            metadata: {
                ...node.metadata,
                groupId: stackId,
                stackOrder: nextOrder,
            },
        };
    });
    return { ok: true, addedCount: toAdd.length, nodes: nextNodes };
}

/**
 * 从堆叠中移出单张成员卡片：
 * - 指定 dropWorldPos（从聚焦浮层拖出）时直接落到该世界坐标；
 * - 未指定时自动在堆叠右侧 +56px 寻找无重叠空位；
 * - 若移出后叠内剩余成员 < 2，则自动解散堆叠容器并将最后 1 张成员同步释放回画布。
 */
export function takeNodeFromStack(
    nodes: readonly CanvasNodeData[],
    stackId: string,
    memberId: string,
    dropWorldPos?: Position,
): { nodes: CanvasNodeData[]; dissolved: boolean; releasedIds: string[] } {
    const stack = nodes.find((n) => n.id === stackId && isStackGroupNode(n));
    const member = nodes.find((n) => n.id === memberId && n.metadata?.groupId === stackId);
    if (!stack || !member || stack.metadata?.locked || member.metadata?.locked) {
        return { nodes: [...nodes], dissolved: false, releasedIds: [] };
    }

    const remaining = getStackMembers(nodes, stackId).filter((n) => n.id !== memberId);
    const shouldDissolve = remaining.length < STACK_MIN_COUNT;

    let targetPos: Position;
    if (dropWorldPos) {
        targetPos = { x: Math.round(dropWorldPos.x), y: Math.round(dropWorldPos.y) };
    } else {
        const x = Math.round(stack.position.x + stack.width + 56);
        let y = Math.round(stack.position.y);
        const hiddenSet = new Set(remaining.map((n) => n.id));
        const collides = (candidateY: number) =>
            nodes.some(
                (other) =>
                    other.id !== memberId &&
                    !hiddenSet.has(other.id) &&
                    !isFrameGroupNode(other) &&
                    other.position.x < x + member.width + 20 &&
                    other.position.x + other.width + 20 > x &&
                    other.position.y < candidateY + member.height + 36 &&
                    other.position.y + other.height + 36 > candidateY,
            );
        for (let step = 0; step < 30 && collides(y); step += 1) {
            y += 64;
        }
        targetPos = { x, y };
    }

    const releasedIds = shouldDissolve ? [memberId, ...remaining.map((n) => n.id)] : [memberId];
    const releasedSet = new Set(releasedIds);

    const nextNodes = nodes
        .filter((n) => !(shouldDissolve && n.id === stackId))
        .map((node) => {
            if (node.id === memberId) {
                const { groupId: _g, stackOrder: _o, ...restMeta } = node.metadata ?? {};
                return { ...node, position: targetPos, metadata: restMeta };
            }
            if (shouldDissolve && releasedSet.has(node.id)) {
                const { groupId: _g, stackOrder: _o, ...restMeta } = node.metadata ?? {};
                return { ...node, metadata: restMeta };
            }
            return node;
        });

    return { nodes: nextNodes, dissolved: shouldDissolve, releasedIds };
}

/** 将指定成员置顶为堆叠封面（stackOrder = 0），其余成员保持原相对顺序递增。 */
export function setStackCoverMember(
    nodes: readonly CanvasNodeData[],
    stackId: string,
    memberId: string,
): CanvasNodeData[] {
    const members = getStackMembers(nodes, stackId);
    const target = members.find((n) => n.id === memberId);
    if (!target) return [...nodes];
    const reordered = [target, ...members.filter((n) => n.id !== memberId)];
    const nextOrderById = new Map(reordered.map((n, index) => [n.id, index]));
    return nodes.map((node) => {
        const nextOrder = nextOrderById.get(node.id);
        if (nextOrder === undefined) return node;
        return {
            ...node,
            metadata: {
                ...node.metadata,
                stackOrder: nextOrder,
            },
        };
    });
}
