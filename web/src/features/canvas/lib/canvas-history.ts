import { canonicalize } from "json-canonicalize";
import type { CanvasConnection, CanvasNodeData, CanvasProject } from "@/shared/types/canvas";
import { diffCanvasFields, type CanvasFieldDiff, type CanvasValueSlot } from "./canvas-operations";
import { nodeReferencesNode } from "./canvas-node-references";

const CANVAS_HISTORY_LIMIT = 50;
const HISTORY_PROJECT_FIELDS = ["backgroundMode", "connectionStyle", "showImageInfo"] as const;
type CanvasHistoryProjectFieldName = (typeof HISTORY_PROJECT_FIELDS)[number];

type CanvasHistoryOrderAnchor = { index: number; prevId?: string; nextId?: string };

type CanvasHistoryEntityChange<T> = {
    id: string;
    kind: "node" | "connection";
    beforePresent: boolean;
    afterPresent: boolean;
    /** 仅新增/删除动作保存必要实体内容；字段修改只保存字段前后值。 */
    before?: T;
    after?: T;
    fields?: CanvasFieldDiff[];
    beforeAnchor?: CanvasHistoryOrderAnchor;
    afterAnchor?: CanvasHistoryOrderAnchor;
};

type CanvasHistoryProjectFieldChange = {
    field: CanvasHistoryProjectFieldName;
    before: CanvasValueSlot;
    after: CanvasValueSlot;
};

export type CanvasHistoryPatch = {
    projectId: string;
    label?: string;
    groupKey?: string;
    nodes: Array<CanvasHistoryEntityChange<CanvasNodeData>>;
    connections: Array<CanvasHistoryEntityChange<CanvasConnection>>;
    fields: CanvasHistoryProjectFieldChange[];
};

type CanvasHistoryApplyResult = { ok: true; project: CanvasProject } | { ok: false; conflict: string };

const dangerousSegments = new Set(["__proto__", "constructor", "prototype"]);

function valueEqual(left: CanvasValueSlot, right: CanvasValueSlot) {
    if (!left.present || !right.present) return left.present === right.present;
    return canonicalize(left.value) === canonicalize(right.value);
}

function deepEntityEqual(left: unknown, right: unknown) {
    if (left === undefined || right === undefined) return left === right;
    return canonicalize(left) === canonicalize(right);
}

function clone<T>(value: T): T {
    return value === undefined ? value : structuredClone(value);
}

function anchorFor<T extends { id: string }>(items: readonly T[], id: string, present: boolean): CanvasHistoryOrderAnchor | undefined {
    if (!present) return undefined;
    const index = items.findIndex((item) => item.id === id);
    if (index < 0) return undefined;
    return {
        index,
        ...(index > 0 ? { prevId: items[index - 1]?.id } : {}),
        ...(index < items.length - 1 ? { nextId: items[index + 1]?.id } : {}),
    };
}

function buildEntityChanges<T extends { id: string }>(kind: "node" | "connection", before: readonly T[], after: readonly T[]): Array<CanvasHistoryEntityChange<T>> {
    const beforeById = new Map(before.map((item) => [item.id, item]));
    const afterById = new Map(after.map((item) => [item.id, item]));
    const changes: Array<CanvasHistoryEntityChange<T>> = [];
    for (const afterItem of after) {
        const beforeItem = beforeById.get(afterItem.id);
        if (!beforeItem) {
            changes.push({
                kind,
                id: afterItem.id,
                beforePresent: false,
                afterPresent: true,
                after: clone(afterItem),
                afterAnchor: anchorFor(after, afterItem.id, true),
            });
            continue;
        }
        if (beforeItem === afterItem) continue;
        const fields = diffCanvasFields(beforeItem, afterItem);
        if (!fields.length) continue;
        changes.push({ kind, id: afterItem.id, beforePresent: true, afterPresent: true, fields });
    }
    for (const beforeItem of before) {
        if (afterById.has(beforeItem.id)) continue;
        changes.push({
            kind,
            id: beforeItem.id,
            beforePresent: true,
            afterPresent: false,
            before: clone(beforeItem),
            beforeAnchor: anchorFor(before, beforeItem.id, true),
        });
    }
    return changes;
}

/** 由一次文档提交的前后快照构造增量补丁（只保留变化字段、存在性与顺序锚点）。 */
export function createCanvasHistoryPatch(
    before: CanvasProject,
    after: CanvasProject,
    options: { label?: string; groupKey?: string } = {},
): CanvasHistoryPatch {
    const fields: CanvasHistoryProjectFieldChange[] = [];
    for (const field of HISTORY_PROJECT_FIELDS) {
        const beforeValue = before[field];
        const afterValue = after[field];
        const hasBefore = Object.prototype.hasOwnProperty.call(before, field) && beforeValue !== undefined;
        const hasAfter = Object.prototype.hasOwnProperty.call(after, field) && afterValue !== undefined;
        if (!hasBefore && !hasAfter) continue;
        if (hasBefore && hasAfter && (beforeValue === afterValue || canonicalize(beforeValue) === canonicalize(afterValue))) continue;
        fields.push({
            field,
            before: hasBefore ? { present: true, value: beforeValue } : { present: false },
            after: hasAfter ? { present: true, value: afterValue } : { present: false },
        });
    }
    return {
        projectId: after.id,
        ...(options.label ? { label: options.label } : {}),
        ...(options.groupKey ? { groupKey: options.groupKey } : {}),
        nodes: buildEntityChanges("node", before.nodes, after.nodes),
        connections: buildEntityChanges("connection", before.connections, after.connections),
        fields,
    };
}

function isEmptyCanvasHistoryPatch(patch: CanvasHistoryPatch) {
    return !patch.nodes.length && !patch.connections.length && !patch.fields.length;
}

function readPath(target: unknown, path: string): CanvasValueSlot {
    const segments = path.split(".");
    let current: unknown = target;
    for (const segment of segments) {
        if (!current || typeof current !== "object" || dangerousSegments.has(segment)) return { present: false };
        if (!Object.prototype.hasOwnProperty.call(current, segment)) return { present: false };
        current = (current as Record<string, unknown>)[segment];
    }
    if (current === undefined) return { present: false };
    return { present: true, value: current };
}

function writePath(target: object, path: string, slot: CanvasValueSlot, createMissingObjects = true) {
    const segments = path.split(".");
    if (segments.some((segment) => dangerousSegments.has(segment))) return;
    let current: object = target;
    for (let index = 0; index < segments.length - 1; index += 1) {
        const segment = segments[index];
        const next = Reflect.get(current, segment);
        if (!next || typeof next !== "object" || Array.isArray(next)) {
            if (!createMissingObjects || !slot.present) return;
            Reflect.set(current, segment, {});
        }
        current = Reflect.get(current, segment) as object;
    }
    const last = segments[segments.length - 1];
    if (slot.present) Reflect.set(current, last, clone(slot.value));
    else Reflect.deleteProperty(current, last);
}

function mergeEntityFields(existing: CanvasFieldDiff[], next: CanvasFieldDiff[]): CanvasFieldDiff[] {
    const byPath = new Map(existing.map((field) => [field.path, field]));
    for (const field of next) {
        const previous = byPath.get(field.path);
        if (!previous) {
            byPath.set(field.path, field);
            continue;
        }
        if (valueEqual(previous.before, field.after)) byPath.delete(field.path);
        else byPath.set(field.path, { path: field.path, before: previous.before, after: field.after });
    }
    // 合并连续输入时，首次新增的嵌套对象记录为整对象路径，后续输入只记录叶子路径；
    // 必须把后代字段折回祖先对象，否则撤销/重做校验的祖先 after 仍是旧快照而整组冲突。
    const fields: CanvasFieldDiff[] = [];
    const ordered = [...byPath.values()].sort((a, b) => a.path.length - b.path.length || a.path.localeCompare(b.path));
    for (const field of ordered) {
        const ancestor = fields.find((candidate) => field.path.startsWith(`${candidate.path}.`));
        if (!ancestor) {
            fields.push({ ...field, before: clone(field.before), after: clone(field.after) });
            continue;
        }
        if (ancestor.after.present) {
            const value = ancestor.after.value && typeof ancestor.after.value === "object" && !Array.isArray(ancestor.after.value)
                ? clone(ancestor.after.value) as Record<string, unknown>
                : {};
            writePath(value, field.path.slice(ancestor.path.length + 1), field.after);
            ancestor.after = { present: true, value };
        }
    }
    return fields.sort((a, b) => a.path.localeCompare(b.path));
}

function mergeEntityChanges<T extends { id: string }>(
    existing: Array<CanvasHistoryEntityChange<T>>,
    next: Array<CanvasHistoryEntityChange<T>>,
): Array<CanvasHistoryEntityChange<T>> {
    const byId = new Map(existing.map((change) => [change.id, change]));
    for (const change of next) {
        const previous = byId.get(change.id);
        if (!previous) {
            byId.set(change.id, change);
            continue;
        }
        if (!previous.beforePresent && !change.beforePresent && change.afterPresent) {
            byId.set(change.id, { ...change, afterAnchor: previous.afterAnchor ?? change.afterAnchor });
        } else if (previous.beforePresent && previous.afterPresent && change.beforePresent && change.afterPresent) {
            const fields = mergeEntityFields(previous.fields || [], change.fields || []);
            if (!fields.length) byId.delete(change.id);
            else byId.set(change.id, { ...previous, fields });
        } else if (!previous.beforePresent && previous.afterPresent && !change.afterPresent) {
            byId.delete(change.id);
        } else if (previous.beforePresent && !previous.afterPresent && change.afterPresent) {
            const fields = diffCanvasFields(previous.before ?? {}, change.after ?? {});
            if (!fields.length) byId.delete(change.id);
            else byId.set(change.id, { id: change.id, kind: previous.kind, beforePresent: true, afterPresent: true, fields });
        } else if (previous.beforePresent && previous.afterPresent && !change.afterPresent) {
            byId.set(change.id, { ...change, before: previous.before, beforeAnchor: previous.beforeAnchor });
        }
    }
    return [...byId.values()];
}

/** 合并同一连续文本分组内的两次补丁（保留最早前值与最新后值）。 */
function mergeCanvasHistoryPatches(earlier: CanvasHistoryPatch, later: CanvasHistoryPatch): CanvasHistoryPatch {
    if (earlier.projectId !== later.projectId) return later;
    const fields = [...earlier.fields];
    for (const field of later.fields) {
        const existing = fields.find((item) => item.field === field.field);
        if (!existing) fields.push(field);
        else if (valueEqual(existing.before, field.after)) fields.splice(fields.indexOf(existing), 1);
        else existing.after = field.after;
    }
    return {
        ...earlier,
        ...(later.groupKey ? { groupKey: later.groupKey } : {}),
        nodes: mergeEntityChanges(earlier.nodes, later.nodes),
        connections: mergeEntityChanges(earlier.connections, later.connections),
        fields,
    };
}

type CanvasHistoryApplyContext = {
    activeTaskNodeIds?: ReadonlySet<string>;
};

function nodeHasActiveTask(node: CanvasNodeData | undefined, context?: CanvasHistoryApplyContext) {
    if (!node) return false;
    if (context?.activeTaskNodeIds?.has(node.id)) return true;
    const status = node.metadata?.status;
    if (status === "loading" || status === "stopping") return true;
    // 仅尚未落到终态的任务占用阻止历史操作；终态节点不再被 clientTaskId 永久占用。
    return Boolean(node.metadata?.clientTaskId) && status === undefined;
}

function nodeReferencedByOthers(project: CanvasProject, nodeId: string, removedNodeIds: ReadonlySet<string>) {
    for (const connection of project.connections) {
        if (connection.fromNodeId === nodeId || connection.toNodeId === nodeId) return "节点仍被连线引用";
    }
    for (const node of project.nodes) {
        if (node.id === nodeId || removedNodeIds.has(node.id)) continue;
        if (nodeReferencesNode(node, nodeId, "all")) return "节点存在新的依赖引用";
    }
    return "";
}

function insertAtAnchor<T extends { id: string }>(items: T[], entity: T, anchor: CanvasHistoryOrderAnchor | undefined): T[] {
    const next = [...items];
    let index = anchor?.index ?? next.length;
    if (anchor?.nextId) {
        const nextIndex = next.findIndex((item) => item.id === anchor.nextId);
        if (nextIndex >= 0) index = nextIndex;
    } else if (anchor?.prevId) {
        const prevIndex = next.findIndex((item) => item.id === anchor.prevId);
        if (prevIndex >= 0) index = prevIndex + 1;
    }
    index = Math.max(0, Math.min(index, next.length));
    next.splice(index, 0, entity);
    return next;
}

function applyEntityChanges<T extends { id: string }>(
    items: T[],
    changes: Array<CanvasHistoryEntityChange<T>>,
    direction: "undo" | "redo",
    options: {
        conflict: (message: string) => never;
        onBeforeMutate?: (live: T | undefined, expected: T | undefined, removing: boolean, hasFieldChanges: boolean) => void;
    },
): T[] {
    let list = [...items];
    for (const change of changes) {
        const removing = direction === "undo" ? !change.beforePresent : !change.afterPresent;
        const adding = direction === "undo" ? !change.afterPresent : !change.beforePresent;
        const expected = direction === "undo" ? change.after : change.before;
        const target = direction === "undo" ? change.before : change.after;
        if (options.onBeforeMutate) {
            const liveItem = list.find((item) => item.id === change.id);
            options.onBeforeMutate(liveItem, expected, removing, Boolean(change.fields?.length));
        }
        if (adding) {
            if (list.some((item) => item.id === change.id)) options.conflict("目标已存在，无法恢复");
            const anchor = direction === "undo" ? change.beforeAnchor : change.afterAnchor;
            list = insertAtAnchor(list, clone(target as T), anchor);
            continue;
        }
        if (removing) {
            const index = list.findIndex((item) => item.id === change.id);
            if (index < 0) options.conflict("目标已删除，无法撤销/重做");
            if (!deepEntityEqual(list[index], expected)) options.conflict("目标内容已被其他修改，无法撤销/重做");
            list = list.filter((item) => item.id !== change.id);
            continue;
        }
        const index = list.findIndex((item) => item.id === change.id);
        if (index < 0) options.conflict("目标已删除，无法撤销/重做");
        const current = clone(list[index]);
        for (const field of change.fields || []) {
            const currentSlot = readPath(current, field.path);
            const expectedSlot = direction === "undo" ? field.after : field.before;
            if (!valueEqual(currentSlot, expectedSlot)) options.conflict("同字段已被其他修改，无法撤销/重做");
            writePath(current, field.path, direction === "undo" ? field.before : field.after);
        }
        list = list.map((item, itemIndex) => (itemIndex === index ? current : item));
    }
    return list;
}

/** 在最新文档上按后值撤销、按前值重做；任一冲突整组停止且不产生部分修改。 */
export function applyCanvasHistoryPatch(
    project: CanvasProject,
    patch: CanvasHistoryPatch,
    direction: "undo" | "redo",
    context?: CanvasHistoryApplyContext,
): CanvasHistoryApplyResult {
    let conflictMessage = "";
    const conflict = (message: string): never => {
        conflictMessage = message;
        throw new Error(message);
    };
    try {
        if (patch.projectId !== project.id) return { ok: false, conflict: "画布已切换" };
        const next = clone(project);
        // 先校验并应用项目字段（兼容可选字段缺省/undefined 槽位）。
        for (const field of patch.fields) {
            const hasCurrent = Object.prototype.hasOwnProperty.call(next, field.field) && next[field.field] !== undefined;
            const currentSlot: CanvasValueSlot = hasCurrent
                ? { present: true, value: next[field.field] }
                : { present: false };
            const expected = direction === "undo" ? field.after : field.before;
            if (!valueEqual(currentSlot, expected)) return { ok: false, conflict: "画布设置已被修改" };
            const target = direction === "undo" ? field.before : field.after;
            if (target.present) Reflect.set(next, field.field, clone(target.value));
            else Reflect.deleteProperty(next, field.field);
        }
        const removedNodeIds = new Set<string>();
        for (const change of patch.nodes) {
            const removingInDirection = direction === "undo" ? !change.beforePresent : !change.afterPresent;
            if (removingInDirection) removedNodeIds.add(change.id);
        }
        // 校验最终依赖图：同一动作移除的连线和组/批次关系不属于外部新增依赖。
        next.nodes = applyEntityChanges(next.nodes, patch.nodes, direction, {
            conflict,
            onBeforeMutate: (liveNode, expectedNode, removing, hasFieldChanges) => {
                // removing 或字段变更时优先核查当前实时节点是否正在运行任务，避免历史快照 expected 漏检新启动的任务。
                const activeNode = liveNode || expectedNode;
                if ((removing || hasFieldChanges) && nodeHasActiveTask(activeNode, context)) {
                    conflict("节点任务正在运行，已停止撤销/重做");
                }
            },
        });
        next.connections = applyEntityChanges(next.connections, patch.connections, direction, { conflict });
        for (const id of removedNodeIds) {
            const dependency = nodeReferencedByOthers(next, id, removedNodeIds);
            if (dependency) conflict(dependency);
        }
        const nodeIds = new Set(next.nodes.map((node) => node.id));
        for (const connection of next.connections) {
            if (!nodeIds.has(connection.fromNodeId) || !nodeIds.has(connection.toNodeId)) {
                conflict("连线依赖的节点不存在，已停止撤销/重做");
            }
        }
        return { ok: true, project: next };
    } catch (error) {
        return { ok: false, conflict: conflictMessage || (error instanceof Error ? error.message : "撤销/重做冲突") };
    }
}

/** 本地增量历史栈：最多 50 个动作组；失败不移动指针；远端/任务不经过此栈。 */
export function createIncrementalCanvasHistory(limit = CANVAS_HISTORY_LIMIT) {
    let past: CanvasHistoryPatch[] = [];
    let future: CanvasHistoryPatch[] = [];
    let openGroupKey: string | null = null;

    function reset() {
        past = [];
        future = [];
        openGroupKey = null;
    }

    function sealGroup() {
        openGroupKey = null;
    }

    function push(patch: CanvasHistoryPatch, options: { mergeGroupKey?: string } = {}) {
        if (isEmptyCanvasHistoryPatch(patch)) return false;
        const groupKey = options.mergeGroupKey;
        const top = past[past.length - 1];
        if (groupKey && openGroupKey === groupKey && top && top.groupKey === groupKey) {
            const merged = mergeCanvasHistoryPatches(top, patch);
            if (isEmptyCanvasHistoryPatch(merged)) {
                past = past.slice(0, -1);
                openGroupKey = null;
            } else {
                past = [...past.slice(0, -1), merged];
            }
            // 任何新的本地动作都必须清空未来栈（即使连续输入刚好抵消为无变化），使未来栈独占的资源可回收。
            future = [];
            return true;
        }
        openGroupKey = groupKey || null;
        past = [...past.slice(-(limit - 1)), patch];
        if (past.length > limit) past = past.slice(past.length - limit);
        future = [];
        return true;
    }

    function peekUndo() {
        return past[past.length - 1];
    }
    function peekRedo() {
        return future[future.length - 1];
    }
    function commitUndo() {
        const entry = past[past.length - 1];
        if (!entry) return undefined;
        past = past.slice(0, -1);
        future = [...future, entry];
        sealGroup();
        return entry;
    }
    function commitRedo() {
        const entry = future[future.length - 1];
        if (!entry) return undefined;
        future = future.slice(0, -1);
        past = [...past, entry];
        sealGroup();
        return entry;
    }

    return {
        push,
        sealGroup,
        reset,
        peekUndo,
        peekRedo,
        commitUndo,
        commitRedo,
        snapshot: () => ({ past: [...past], future: [...future] }),
        canUndo: () => past.length > 0,
        canRedo: () => future.length > 0,
        past: () => past,
        future: () => future,
    };
}
