import type { CanvasOperation } from "@/shared/api/user-data";
import type { CanvasAgentChangeEvent } from "@/shared/types/state-ports";

type AgentCanvasPatchDecision =
    | { kind: "apply"; baseRevision: number; revision: number; mutationId?: string; operations: CanvasOperation[] }
    | { kind: "skip"; revision: number }
    | { kind: "reload"; reason: string };

function isCanvasOperation(value: unknown): value is CanvasOperation {
    if (!value || typeof value !== "object") return false;
    const type = (value as { type?: unknown }).type;
    return typeof type === "string" && ["create_canvas", "create_node", "patch_node", "remove_node", "create_connection", "update_connection", "remove_connection", "set_field"].includes(type);
}

/**
 * Agent 增量是否可按 revision 连续应用到已确认基线：
 * - 已应用版本（revision <= 已确认）直接跳过；
 * - 只有 baseRevision === 已确认版本且 revision === baseRevision + 1 且操作合法才应用；
 * - 版本缺口、乱序、同版异内容、项目不符、无法保证完整公开载荷时转为受控回读。
 */
export function decideAgentCanvasPatch(input: {
    canvasId: string;
    acknowledgedRevision: number;
    event: CanvasAgentChangeEvent;
}): AgentCanvasPatchDecision {
    const { event, acknowledgedRevision } = input;
    const eventProjectId = event.projectId || event.canvasId;
    if (eventProjectId && eventProjectId !== input.canvasId) return { kind: "reload", reason: "事件项目与当前画布不匹配" };
    const revision = event.revision;
    const baseRevision = event.baseRevision;
    if (typeof revision !== "number" || !Number.isSafeInteger(revision) || revision < 0) return { kind: "reload", reason: "事件缺少有效版本" };
    if (revision <= acknowledgedRevision) return { kind: "skip", revision };
    if (typeof baseRevision !== "number" || !Number.isSafeInteger(baseRevision) || baseRevision !== acknowledgedRevision) {
        return { kind: "reload", reason: "Agent 增量基线不连续" };
    }
    if (revision !== baseRevision + 1) return { kind: "reload", reason: "Agent 增量版本跳跃" };
    if (!Array.isArray(event.operations) || !event.operations.length || !event.operations.every(isCanvasOperation)) {
        return { kind: "reload", reason: "Agent 增量载荷不可安全应用" };
    }
    return {
        kind: "apply",
        baseRevision,
        revision,
        ...(typeof event.mutationId === "string" && event.mutationId ? { mutationId: event.mutationId } : {}),
        operations: event.operations,
    };
}
