import type { CanvasOperation, CanvasOperationsRequest } from "@/shared/api/user-data";
import type { CanvasProject } from "@/shared/types/canvas";

const CANVAS_OPERATION_FIELDS = [
    "title",
    "chatSessions",
    "activeChatId",
    "agentConfig",
    "backgroundMode",
    "showImageInfo",
    "sidePanel",
    "agentPanel",
    "autoTitlePending",
    "pendingAgentRequest",
] as const;

function canvasOperationValue(value: unknown) {
    return value === undefined ? null : value;
}

function canvasOperationValueEqual(left: unknown, right: unknown) {
    return JSON.stringify(left) === JSON.stringify(right);
}

function diffCanvasObject(before: Record<string, unknown>, after: Record<string, unknown>, prefix = "") {
    const patch: Record<string, unknown> = {};
    const previous: Record<string, unknown> = {};
    const keys = [...new Set([...Object.keys(before), ...Object.keys(after)])].sort();
    for (const key of keys) {
        const path = prefix ? `${prefix}.${key}` : key;
        const hasBefore = Object.prototype.hasOwnProperty.call(before, key);
        const hasAfter = Object.prototype.hasOwnProperty.call(after, key);
        const oldValue = before[key];
        const newValue = after[key];
        if (oldValue === undefined && newValue === undefined) continue;
        if (hasBefore && hasAfter && oldValue && newValue && typeof oldValue === "object" && typeof newValue === "object" && !Array.isArray(oldValue) && !Array.isArray(newValue)) {
            const nested = diffCanvasObject(oldValue as Record<string, unknown>, newValue as Record<string, unknown>, path);
            Object.assign(patch, nested.patch);
            Object.assign(previous, nested.previous);
            continue;
        }
        if (canvasOperationValueEqual(canvasOperationValue(oldValue), canvasOperationValue(newValue))) continue;
        previous[path] = canvasOperationValue(oldValue);
        patch[path] = canvasOperationValue(newValue);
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
                chatSessions: next.chatSessions,
                activeChatId: next.activeChatId,
                agentConfig: next.agentConfig,
                backgroundMode: next.backgroundMode,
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
        const diff = diffCanvasObject(previous as unknown as Record<string, unknown>, node as unknown as Record<string, unknown>);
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
        const previousValue = canvasOperationValue(base[field]);
        const nextValue = canvasOperationValue(next[field]);
        if (!canvasOperationValueEqual(previousValue, nextValue)) {
            operations.push({ type: "set_field", field, value: nextValue, beforeValue: previousValue });
        }
    }
    return operations;
}


export function repairPendingCanvasMutationRequest(request: CanvasOperationsRequest, baseline?: CanvasProject, prepared?: CanvasProject): CanvasOperationsRequest {
    let changed = false;
    const create = request.operations.find((operation) => operation.type === "create_canvas");
    const createdFields = new Set(create && create.type === "create_canvas" ? Object.keys(create.patch || {}) : []);
    const kept = request.operations.filter((operation) => {
        if (!create || operation.type !== "set_field" || !createdFields.has(operation.field)) return true;
        changed = true;
        return false;
    });
    const operations = kept
        .map((operation) => {
            if (operation.type === "patch_node" && (!Object.keys(operation.patch).length || !Object.keys(operation.before || {}).length)) {
                const beforeNode = baseline?.nodes.find((node) => node.id === operation.id);
                const afterNode = prepared?.nodes.find((node) => node.id === operation.id);
                if (beforeNode && afterNode) {
                    const diff = diffCanvasObject(beforeNode as unknown as Record<string, unknown>, afterNode as unknown as Record<string, unknown>);
                    changed = true;
                    if (!Object.keys(diff.patch).length) return undefined;
                    return { ...operation, patch: diff.patch, before: diff.previous };
                }
            }
            if (operation.type !== "set_field") return operation;
            const hasBefore = Object.prototype.hasOwnProperty.call(operation, "beforeValue") && operation.beforeValue !== undefined;
            const hasValue = Object.prototype.hasOwnProperty.call(operation, "value") && operation.value !== undefined;
            if (hasBefore && hasValue) return operation;
            changed = true;
            return {
                ...operation,
                value: hasValue ? operation.value : canvasOperationValue(prepared?.[operation.field]),
                beforeValue: hasBefore ? operation.beforeValue : canvasOperationValue(baseline?.[operation.field]),
            };
        })
        .filter((operation): operation is CanvasOperation => operation !== undefined);
    return changed ? { ...request, operations } : request;
}
