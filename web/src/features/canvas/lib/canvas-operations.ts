import type { CanvasOperation, CanvasOperationsRequest } from "@/shared/api/user-data";
import type { CanvasProject } from "@/shared/types/canvas";
import { projectChatSessionsForStorage } from "./canvas-agent-session-storage";

const CANVAS_OPERATION_FIELDS = [
    "title",
    "chatSessions",
    "activeChatId",
    "agentConfig",
    "backgroundMode",
    "connectionStyle",
    "showImageInfo",
    "sidePanel",
    "agentPanel",
    "autoTitlePending",
    "pendingAgentRequest",
] as const;

export type CanvasValueSlot = { present: boolean; value?: unknown };

export type CanvasFieldDiff = {
    path: string;
    before: CanvasValueSlot;
    after: CanvasValueSlot;
};

function canvasOperationValue(value: unknown) {
    return value === undefined ? null : value;
}

function canvasOperationValueEqual(left: unknown, right: unknown) {
    return JSON.stringify(left) === JSON.stringify(right);
}

/** 单一字段差异核心：同时服务云端操作 patch/before 与本地增量历史（保留存在性）。 */
export function diffCanvasFields(before: object, after: object, prefix = ""): CanvasFieldDiff[] {
    const fields: CanvasFieldDiff[] = [];
    const keys = [...new Set([...Object.keys(before), ...Object.keys(after)])].sort();
    for (const key of keys) {
        const path = prefix ? `${prefix}.${key}` : key;
        const oldValue = Reflect.get(before, key);
        const newValue = Reflect.get(after, key);
        const hasBefore = Object.prototype.hasOwnProperty.call(before, key) && oldValue !== undefined;
        const hasAfter = Object.prototype.hasOwnProperty.call(after, key) && newValue !== undefined;
        if (!hasBefore && !hasAfter) continue;
        if (hasBefore && hasAfter && oldValue && newValue && typeof oldValue === "object" && typeof newValue === "object" && !Array.isArray(oldValue) && !Array.isArray(newValue)) {
            fields.push(...diffCanvasFields(oldValue, newValue, path));
            continue;
        }
        if (hasBefore === hasAfter && canvasOperationValueEqual(canvasOperationValue(oldValue), canvasOperationValue(newValue))) continue;
        fields.push({
            path,
            before: hasBefore ? { present: true, value: oldValue } : { present: false },
            after: hasAfter ? { present: true, value: newValue } : { present: false },
        });
    }
    return fields;
}

function diffCanvasObject(before: object, after: object) {
    const patch: Record<string, unknown> = {};
    const previous: Record<string, unknown> = {};
    for (const field of diffCanvasFields(before, after)) {
        previous[field.path] = canvasOperationValue(field.before.present ? field.before.value : undefined);
        patch[field.path] = canvasOperationValue(field.after.present ? field.after.value : undefined);
    }
    return { patch, previous };
}

export function buildCanvasOperations(base: CanvasProject | undefined, next: CanvasProject): CanvasOperation[] {
    const operations: CanvasOperation[] = [];
    if (!base) {
        operations.push({
            type: "create_canvas",
            id: next.id,
            patch: {
                title: next.title,
                chatSessions: projectChatSessionsForStorage(next.chatSessions),
                activeChatId: next.activeChatId,
                agentConfig: next.agentConfig,
                backgroundMode: next.backgroundMode,
                ...(next.connectionStyle !== undefined ? { connectionStyle: next.connectionStyle } : {}),
                showImageInfo: next.showImageInfo,
                sidePanel: next.sidePanel,
                agentPanel: next.agentPanel,
                autoTitlePending: next.autoTitlePending,
                pendingAgentRequest: next.pendingAgentRequest,
            },
        });
    }
    const baseNodes = new Map((base?.nodes || []).map((node) => [node.id, node]));
    const nextNodes = new Map(next.nodes.map((node) => [node.id, node]));
    for (const node of next.nodes) {
        const previous = baseNodes.get(node.id);
        if (!previous) {
            operations.push({ type: "create_node", node });
            continue;
        }
        const diff = diffCanvasObject(previous, node);
        if (Object.keys(diff.patch).length) {
            const taskTime = diff.patch["metadata.taskUpdatedAt"];
            const taskId = previous.metadata?.taskId;
            if (
                typeof taskTime === "string" &&
                taskTime.trim() &&
                typeof taskId === "string" &&
                taskId.trim() &&
                taskId === node.metadata?.taskId &&
                !Object.hasOwn(diff.previous, "metadata.taskId")
            ) {
                diff.previous["metadata.taskId"] = taskId;
            }
            operations.push({ type: "patch_node", id: node.id, patch: diff.patch, before: diff.previous });
        }
    }
    for (const node of base?.nodes || []) {
        if (!nextNodes.has(node.id)) operations.push({ type: "remove_node", id: node.id, expected: node });
    }
    const baseConnections = new Map((base?.connections || []).map((connection) => [connection.id, connection]));
    const nextConnections = new Map(next.connections.map((connection) => [connection.id, connection]));
    for (const connection of next.connections) {
        const previous = baseConnections.get(connection.id);
        if (previous && !canvasOperationValueEqual(previous, connection)) {
            operations.push({ type: "update_connection", id: connection.id, connection, expected: previous });
        } else if (!previous) {
            operations.push({ type: "create_connection", connection });
        }
    }
    for (const connection of base?.connections || []) {
        if (!nextConnections.has(connection.id)) operations.push({ type: "remove_connection", id: connection.id, expected: connection });
    }
    if (!base) return operations;
    for (const field of CANVAS_OPERATION_FIELDS) {
        if ((field === "activeChatId" || field === "pendingAgentRequest") && !base[field] && !next[field]) continue;
        if (field === "chatSessions" && (!base[field] || base[field]?.length === 0) && (!next[field] || next[field]?.length === 0)) continue;
        const previousValue = canvasOperationValue(field === "chatSessions" ? projectChatSessionsForStorage(base.chatSessions) : base[field]);
        const nextValue = canvasOperationValue(field === "chatSessions" ? projectChatSessionsForStorage(next.chatSessions) : next[field]);
        if (!canvasOperationValueEqual(previousValue, nextValue)) {
            operations.push({ type: "set_field", field, value: nextValue, beforeValue: previousValue });
        }
    }
    return operations;
}


function setDeepValue(target: object, path: string, value: unknown, removeNull = false) {
    const segments = path.split(".").filter(Boolean);
    if (!segments.length) return;
    let current: object = target;
    for (let index = 0; index < segments.length - 1; index += 1) {
        const segment = segments[index];
        if (segment === "__proto__" || segment === "constructor" || segment === "prototype") return;
        const next = Reflect.get(current, segment);
        if (!next || typeof next !== "object" || Array.isArray(next)) {
            if (value === undefined || (removeNull && value === null)) return;
            Reflect.set(current, segment, {});
        }
        current = Reflect.get(current, segment) as object;
    }
    const last = segments[segments.length - 1];
    if (last === "__proto__" || last === "constructor" || last === "prototype") return;
    if (value === undefined || (removeNull && value === null)) Reflect.deleteProperty(current, last);
    else Reflect.set(current, last, value);
}

/** 将一批已提交画布操作应用到投影文档（Agent 增量/基线重放共用纯函数）；无法安全应用时抛错由调用方回读。 */
export function applyCanvasOperationsToProject(base: CanvasProject, operations: readonly CanvasOperation[], revision?: number): CanvasProject {
    const next = structuredClone(base);
    for (const operation of operations) {
        switch (operation.type) {
            case "create_canvas": {
                if (operation.id !== base.id) throw new Error("画布操作目标不匹配");
                const patch = operation.patch || {};
                for (const [key, value] of Object.entries(patch)) {
                    if (key === "connectionStyle" && value === null) delete next.connectionStyle;
                    else if (value !== undefined) Reflect.set(next, key, value);
                }
                break;
            }
            case "create_node": {
                if (!operation.node?.id) throw new Error("画布操作节点无效");
                if (next.nodes.some((node) => node.id === operation.node.id)) throw new Error("画布操作节点已存在");
                next.nodes = [...next.nodes, structuredClone(operation.node)];
                break;
            }
            case "patch_node": {
                if (!operation.id) throw new Error("画布操作节点无效");
                const index = next.nodes.findIndex((node) => node.id === operation.id);
                if (index < 0) throw new Error("画布操作节点不存在");
                const node = structuredClone(next.nodes[index]);
                for (const [path, value] of Object.entries(operation.patch || {})) setDeepValue(node, path, value, true);
                next.nodes = next.nodes.map((item, itemIndex) => (itemIndex === index ? node : item));
                break;
            }
            case "remove_node": {
                if (!operation.id) throw new Error("画布操作节点无效");
                if (!next.nodes.some((node) => node.id === operation.id)) throw new Error("画布操作节点不存在");
                next.nodes = next.nodes.filter((node) => node.id !== operation.id);
                next.connections = next.connections.filter((connection) => connection.fromNodeId !== operation.id && connection.toNodeId !== operation.id);
                break;
            }
            case "create_connection": {
                if (!operation.connection?.id) throw new Error("画布操作连线无效");
                if (next.connections.some((connection) => connection.id === operation.connection.id)) throw new Error("画布操作连线已存在");
                next.connections = [...next.connections, structuredClone(operation.connection)];
                break;
            }
            case "update_connection": {
                if (!operation.id) throw new Error("画布操作连线无效");
                const index = next.connections.findIndex((connection) => connection.id === operation.id);
                if (index < 0) throw new Error("画布操作连线不存在");
                next.connections = next.connections.map((item, itemIndex) => (itemIndex === index ? structuredClone(operation.connection) : item));
                break;
            }
            case "remove_connection": {
                if (!operation.id) throw new Error("画布操作连线无效");
                if (!next.connections.some((connection) => connection.id === operation.id)) throw new Error("画布操作连线不存在");
                next.connections = next.connections.filter((connection) => connection.id !== operation.id);
                break;
            }
            case "set_field": {
                if (operation.field === "connectionStyle" && operation.value === null) {
                    delete next.connectionStyle;
                } else {
                    Reflect.set(next, operation.field, operation.value);
                }
                break;
            }
        }
    }
    if (typeof revision === "number") next.revision = revision;
    return next;
}

export function validateCanvasMutationRequest(request: CanvasOperationsRequest) {
    const { operations, baseRevision } = request;
    const create = operations[0]?.type === "create_canvas";
    if (!operations.length || (create ? baseRevision !== undefined : !Number.isSafeInteger(baseRevision) || !baseRevision || baseRevision < 1)) {
        throw new Error("画布待同步请求版本无效");
    }
    for (const [index, op] of operations.entries()) {
        if ((op.type === "create_canvas" && index !== 0) ||
            (op.type === "set_field" && (op.value === undefined || op.beforeValue === undefined)) ||
            (op.type === "patch_node" && (!Object.keys(op.patch).length || !Object.keys(op.before ?? {}).length))) {
            throw new Error("画布待同步操作无效");
        }
    }
}
