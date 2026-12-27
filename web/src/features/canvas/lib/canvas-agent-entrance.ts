type Entrance = { at: number; delay: number };

/**
 * Agent 新建的节点与连线按创建顺序错峰入场；标记发生在挂载前，过期后不重播。
 */
const ENTRANCE_TTL_MS = 4_000;
const NODE_STAGGER_MS = 28;
const CONNECTION_STAGGER_MS = 10;
const MAX_DELAY_MS = 900;
const MAX_ENTRIES = 600;
const entrances = new Map<string, Entrance>();

function now() {
    return typeof performance !== "undefined" ? performance.now() : Date.now();
}

function prune(current: number) {
    for (const [key, entrance] of entrances) {
        if (current - entrance.at > ENTRANCE_TTL_MS) entrances.delete(key);
    }
    while (entrances.size > MAX_ENTRIES) {
        const oldest = entrances.keys().next().value;
        if (oldest === undefined) break;
        entrances.delete(oldest);
    }
}

export function markAgentCanvasEntrance(nodeIds: readonly string[], connectionIds: readonly string[]) {
    if (!nodeIds.length && !connectionIds.length) return;
    const current = now();
    prune(current);
    nodeIds.forEach((id, index) => entrances.set(`node:${id}`, { at: current, delay: Math.min(MAX_DELAY_MS, index * NODE_STAGGER_MS) }));
    const lead = Math.min(MAX_DELAY_MS, nodeIds.length * NODE_STAGGER_MS) + 160;
    connectionIds.forEach((id, index) => entrances.set(`connection:${id}`, { at: current, delay: Math.min(MAX_DELAY_MS + 400, lead + index * CONNECTION_STAGGER_MS) }));
}

function remainingDelay(key: string): number | null {
    const entrance = entrances.get(key);
    if (!entrance) return null;
    const elapsed = now() - entrance.at;
    if (elapsed > ENTRANCE_TTL_MS) {
        entrances.delete(key);
        return null;
    }
    return Math.max(0, Math.round(entrance.delay - elapsed));
}

export function agentNodeEntranceDelay(nodeId: string): number | null {
    return remainingDelay(`node:${nodeId}`);
}

export function agentConnectionEntranceDelay(connectionId: string): number | null {
    return remainingDelay(`connection:${connectionId}`);
}

export function prefersReducedMotion() {
    return typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export function clearAgentCanvasEntrance() {
    entrances.clear();
}
