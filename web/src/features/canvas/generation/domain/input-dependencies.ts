import { canonicalize } from "json-canonicalize";

import type { CanvasGenerationInputSnapshot, CanvasGenerationInputSnapshotEntry } from "@/shared/types/canvas";
import type { EffectiveInput, ResolvedGenerationInputs } from "./effective-inputs";

/** 生成结果产生时消费的有效输入快照，用于判断当前输入是否已经变化。 */
type GenerationInputSnapshot = CanvasGenerationInputSnapshot;

export type GenerationInputSnapshotContext = {
    prompt?: string;
    model?: string;
    parameters?: string;
};

type InputChangeKind = "added" | "removed" | "changed";

type InputChange = {
    kind: InputChangeKind;
    /** 角色 + 顺序构成稳定槽位；资源变化发生在同一槽位内。 */
    slot: string;
    role?: EffectiveInput["role"];
    order?: number;
    message: string;
};

function normalizeNestedJsonStrings(value: unknown): unknown {
    if (Array.isArray(value)) return value.map(normalizeNestedJsonStrings);
    if (value && typeof value === "object") {
        const out: Record<string, unknown> = {};
        for (const [key, entry] of Object.entries(value as Record<string, unknown>)) {
            if (entry !== undefined) out[key] = normalizeNestedJsonStrings(entry);
        }
        return out;
    }
    if (typeof value === "string") {
        const trimmed = value.trim();
        if ((trimmed.startsWith("{") && trimmed.endsWith("}")) || (trimmed.startsWith("[") && trimmed.endsWith("]"))) {
            try {
                return canonicalize(normalizeNestedJsonStrings(JSON.parse(trimmed)));
            } catch {
                return value;
            }
        }
    }
    return value;
}

/** 复用全仓统一的 RFC 8785 json-canonicalize 规范化参数快照（含嵌套 JSON 字符串），彻底杜绝跨端/数据库重排键序产生假变更。 */
function canonicalizeParameters(raw?: string): string {
    const trimmed = (raw || "").trim();
    if (!trimmed) return "";
    try {
        return canonicalize(normalizeNestedJsonStrings(JSON.parse(trimmed)));
    } catch {
        return trimmed;
    }
}

function normalizedContext(context?: GenerationInputSnapshotContext) {
    return {
        prompt: (context?.prompt || "").trim(),
        model: (context?.model || "").trim(),
        parameters: canonicalizeParameters(context?.parameters),
    };
}

/** 快照只保存生成语义：布局、标签、临时 URL、未采纳候选都不参与。 */
export function createGenerationInputSnapshot(
    resolved: Pick<ResolvedGenerationInputs, "references">,
    context?: GenerationInputSnapshotContext,
): GenerationInputSnapshot {
    const entries: CanvasGenerationInputSnapshotEntry[] = resolved.references.map((reference) => ({
        role: reference.role,
        order: reference.order,
        kind: reference.kind,
        ...(reference.nodeId ? { nodeId: reference.nodeId } : {}),
        ...(reference.resourceId ? { resourceId: reference.resourceId } : {}),
        resolution: reference.resolution,
        ...(reference.kind === "text" && reference.text ? { text: reference.text } : {}),
    }));
    const normalized = normalizedContext(context);
    return {
        fingerprint: snapshotFingerprint({ entries, ...normalized }),
        entries,
        prompt: normalized.prompt,
        ...(normalized.model ? { model: normalized.model } : {}),
        ...(normalized.parameters ? { parameters: normalized.parameters } : {}),
    };
}

function snapshotFingerprint(snapshot: { entries: CanvasGenerationInputSnapshotEntry[]; prompt: string; model: string; parameters: string }) {
    return canonicalize([
        snapshot.entries.map((entry) => [entry.role, entry.order, entry.kind, entry.resourceId || entry.nodeId || "", entry.resolution, entry.kind === "text" ? entry.text || "" : ""]),
        snapshot.prompt,
        snapshot.model,
        snapshot.parameters,
    ]);
}

function slotKey(entry: Pick<EffectiveInput, "role" | "order">) {
    return `${entry.role}:${entry.order}`;
}

function entryIdentity(entry: Pick<EffectiveInput, "kind" | "resourceId" | "nodeId" | "text">) {
    if (entry.kind === "text") return `text:${entry.text || ""}`;
    return entry.resourceId || entry.nodeId || "";
}

function entryLabel(entry: Pick<EffectiveInput, "role" | "order" | "kind">) {
    const roleName: Record<string, string> = {
        reference: "参考",
        "source-text": "文本来源",
        "first-frame": "首帧",
        "last-frame": "尾帧",
        mask: "蒙版",
    };
    return `${roleName[entry.role] || entry.role}（${entry.kind} #${entry.order + 1}）`;
}

/** 逐槽位比较消费输入与当前输入，给出可解释的字段级变化。 */
export function diffGenerationInputSnapshots(
    consumed: Pick<GenerationInputSnapshot, "entries"> & Partial<Pick<GenerationInputSnapshot, "prompt" | "model" | "parameters">>,
    current: Pick<ResolvedGenerationInputs, "references">,
    currentContext?: GenerationInputSnapshotContext,
): InputChange[] {
    const consumedBySlot = new Map(consumed.entries.map((entry) => [slotKey(entry), entry]));
    const currentBySlot = new Map(current.references.map((entry) => [slotKey(entry), entry]));
    const slots = new Set([...consumedBySlot.keys(), ...currentBySlot.keys()]);
    const changes: InputChange[] = [];
    for (const slot of slots) {
        const before = consumedBySlot.get(slot);
        const after = currentBySlot.get(slot);
        if (before && !after) {
            changes.push({ kind: "removed", slot, role: before.role, order: before.order, message: `${entryLabel(before)}已移除` });
            continue;
        }
        if (!before && after) {
            changes.push({ kind: "added", slot, role: after.role, order: after.order, message: `新增${entryLabel(after)}` });
            continue;
        }
        if (!before || !after) continue;
        if (before.kind !== after.kind || before.resolution !== after.resolution || entryIdentity(before) !== entryIdentity(after)) {
            changes.push({ kind: "changed", slot, role: after.role, order: after.order, message: `${entryLabel(after)}的来源或版本已变化` });
        }
    }
    const nextContext = normalizedContext(currentContext);
    if (consumed.prompt !== undefined && (consumed.prompt || "").trim() !== nextContext.prompt) {
        changes.push({ kind: "changed", slot: "prompt", message: "提示词已修改" });
    }
    const modelChanged = (consumed.model || "").trim() !== nextContext.model;
    const parametersChanged = canonicalizeParameters(consumed.parameters) !== nextContext.parameters;
    if (modelChanged || parametersChanged) {
        changes.push({ kind: "changed", slot: "config", message: modelChanged ? "模型或渠道已变化" : "生成参数已变化" });
    }
    return changes;
}

/** 下游依赖节点：只描述分析所需事实，不写文档，也不发起生成。 */
export type DependencyNodeState = {
    nodeId: string;
    title?: string;
    /** 已有可失效的生成/编辑结果。没有结果的节点不展示过期提示。 */
    hasResult: boolean;
    /** 结果产生时的实际输入快照；缺失表示无法证明结果是否过期。 */
    consumed?: GenerationInputSnapshot;
    current: Pick<ResolvedGenerationInputs, "references">;
    currentContext?: GenerationInputSnapshotContext;
    /** 显式上游节点，用于没有绑定节点 ID 的资源引用。 */
    upstreamNodeIds?: readonly string[];
};

type DependencyImpactStatus = "current" | "input-changed" | "potentially-affected" | "blocked" | "cyclic";

type DependencyImpact = {
    nodeId: string;
    title?: string;
    status: DependencyImpactStatus;
    changes: InputChange[];
    /** 从一个直接变化的上游到当前节点的传播路径。 */
    paths: string[][];
    /** 当前无法核对原因的说明，例如缺少消费快照。 */
    reason?: string;
    cycle?: string[];
};

type DependencyImpactResult = {
    impacts: DependencyImpact[];
    changedNodeIds: string[];
    affectedNodeIds: string[];
    cyclicNodeIds: string[];
};

function upstreamOf(state: DependencyNodeState): string[] {
    const ids = new Set<string>(state.upstreamNodeIds || []);
    for (const reference of state.current.references) {
        if (reference.nodeId) ids.add(reference.nodeId);
    }
    return [...ids];
}

function snapshotInputOnlyFrom(state: DependencyNodeState, upstreamId: string) {
    // 固定版本引用不跟随上游变化；该节点不构成传播通道。
    const refs = state.current.references.filter((reference) => reference.nodeId === upstreamId);
    return refs.length > 0 && refs.every((reference) => reference.resolution === "snapshot");
}

/** 找出有向图中的循环节点集合（Tarjan 强连通分量），用于提示环路并阻断无限传播。 */
function findCycles(adjacency: Map<string, string[]>): { nodes: Set<string>; components: string[][] } {
    let index = 0;
    const indices = new Map<string, number>();
    const low = new Map<string, number>();
    const stack: string[] = [];
    const onStack = new Set<string>();
    const nodes = new Set<string>();
    const components: string[][] = [];

    const visit = (node: string) => {
        indices.set(node, index);
        low.set(node, index);
        index++;
        stack.push(node);
        onStack.add(node);
        for (const next of adjacency.get(node) || []) {
            if (!indices.has(next)) {
                visit(next);
                low.set(node, Math.min(low.get(node)!, low.get(next)!));
            } else if (onStack.has(next)) {
                low.set(node, Math.min(low.get(node)!, indices.get(next)!));
            }
        }
        if (low.get(node) !== indices.get(node)) return;
        const component: string[] = [];
        while (stack.length) {
            const member = stack.pop()!;
            onStack.delete(member);
            component.push(member);
            if (member === node) break;
        }
        const hasCycle = component.length > 1 || (adjacency.get(component[0]) || []).includes(component[0]);
        if (hasCycle) {
            for (const member of component) nodes.add(member);
            components.push(component.sort());
        }
    };
    for (const node of adjacency.keys()) if (!indices.has(node)) visit(node);
    return { nodes, components };
}

/**
 * 下游失效与影响分析：
 * - 已有结果且消费快照与当前有效输入不一致 => input-changed（直接失效），同时列出字段变化；
 * - 上游直接失效但本节点仍引用旧结果 => potentially-affected，只提示，不自动重算；
 * - 固定版本引用（snapshot）阻断传播；未生成结果的节点不提示失效；
 * - 链路/菱形只计算一次；存在环路时标记 cycle，不继续无限传播；
 * - 布局、标签、签名 URL 变化不参与，因为它不进入有效输入指纹。
 * 分析严格只读，不创建任务、不修改文档。
 */
export function analyzeDependencyImpact(states: readonly DependencyNodeState[]): DependencyImpactResult {
    const byId = new Map(states.map((state) => [state.nodeId, state]));
    const adjacency = new Map<string, string[]>();
    const reverse = new Map<string, string[]>();
    for (const state of states) {
        const upstream = upstreamOf(state);
        adjacency.set(state.nodeId, upstream.filter((id) => byId.has(id)));
    }
    for (const [consumer, upstream] of adjacency) {
        for (const source of upstream) {
            const consumers = reverse.get(source) || [];
            consumers.push(consumer);
            reverse.set(source, consumers);
        }
    }
    const { nodes: cyclicNodeIds, components } = findCycles(adjacency);
    const impacts = new Map<string, DependencyImpact>();
    const changedNodeIds: string[] = [];

    for (const state of states) {
        const base: DependencyImpact = { nodeId: state.nodeId, ...(state.title ? { title: state.title } : {}), status: "current", changes: [], paths: [] };
        if (cyclicNodeIds.has(state.nodeId)) {
            const cycle = components.find((component) => component.includes(state.nodeId)) || [state.nodeId];
            impacts.set(state.nodeId, { ...base, status: "cyclic", cycle, reason: "依赖存在环路，无法确定重算顺序" });
            continue;
        }
        if (!state.hasResult) {
            impacts.set(state.nodeId, base);
            continue;
        }
        if (!state.consumed) {
            impacts.set(state.nodeId, { ...base, status: "blocked", reason: "缺少结果的输入快照，无法确认是否仍基于当前输入" });
            continue;
        }
        const changes = diffGenerationInputSnapshots(state.consumed, state.current, state.currentContext);
        if (changes.length) {
            changedNodeIds.push(state.nodeId);
            impacts.set(state.nodeId, { ...base, status: "input-changed", changes });
            continue;
        }
        impacts.set(state.nodeId, base);
    }

    // 传播潜在影响：上游直接变化只让尚未采纳新结果的下游显示可能受影响。
    const queue: Array<{ nodeId: string; path: string[] }> = changedNodeIds.map((nodeId) => ({ nodeId, path: [nodeId] }));
    const visitedPaths = new Set<string>();
    while (queue.length) {
        const { nodeId, path } = queue.shift()!;
        for (const consumerId of reverse.get(nodeId) || []) {
            const consumer = byId.get(consumerId);
            const impact = impacts.get(consumerId);
            if (!consumer || !impact || cyclicNodeIds.has(consumerId)) continue;
            // 固定版本引用不接受上游新版本，不会因此失效。
            if (snapshotInputOnlyFrom(consumer, nodeId)) continue;
            const nextPath = [...path, consumerId];
            const pathKey = nextPath.join(">");
            if (visitedPaths.has(pathKey)) continue;
            visitedPaths.add(pathKey);
            if (impact.status === "current" || impact.status === "potentially-affected") {
                if (!impact.paths.some((existing) => existing.join(">") === pathKey)) impact.paths.push(nextPath);
                if (consumer.hasResult && impact.status === "current") {
                    impacts.set(consumerId, { ...impact, status: "potentially-affected" });
                }
            }
            // 沿链路继续查找更下游；路径上限防止异常图无限扩散。
            if (nextPath.length < states.length && !snapshotInputOnlyFrom(consumer, nodeId)) {
                queue.push({ nodeId: consumerId, path: nextPath });
            }
        }
    }

    const list = states.map((state) => impacts.get(state.nodeId)!);
    return {
        impacts: list,
        changedNodeIds: list.filter((item) => item.status === "input-changed").map((item) => item.nodeId),
        affectedNodeIds: list.filter((item) => item.status === "potentially-affected").map((item) => item.nodeId),
        cyclicNodeIds: [...cyclicNodeIds].sort(),
    };
}
