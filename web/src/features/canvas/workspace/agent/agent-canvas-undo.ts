import type { CanvasAgentToolEvent, CanvasUndoReceipt } from "@/shared/types/canvas-assistant-session";

const SNAPSHOT_HASH_PATTERN = /^[a-f\d]{64}$/iu;

function readNonEmptyString(value: unknown): string | null {
    if (typeof value !== "string") return null;
    const trimmed = value.trim();
    return trimmed.length > 0 ? trimmed : null;
}

function normalizeCanvasUndoReceipt(raw: unknown): CanvasUndoReceipt | null {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
    const record = raw as Record<string, unknown>;
    const runId = readNonEmptyString(record.runId);
    const canvasId = readNonEmptyString(record.canvasId);
    const stepId = readNonEmptyString(record.stepId);
    const expectedSnapshotHash = readNonEmptyString(record.expectedSnapshotHash);
    if (!runId || !canvasId || !stepId || !expectedSnapshotHash) return null;
    if (!SNAPSHOT_HASH_PATTERN.test(expectedSnapshotHash)) return null;
    return { runId, canvasId, stepId, expectedSnapshotHash };
}

/** 从事件顶层 undo 或工具 result.undo 提取并校验合法的 CAS 撤销回执。 */
export function extractCanvasUndoReceipt(source: { undo?: unknown; result?: Record<string, unknown> }): CanvasUndoReceipt | undefined {
    const direct = normalizeCanvasUndoReceipt(source.undo);
    if (direct) return direct;
    if (source.result && typeof source.result === "object" && !Array.isArray(source.result)) {
        const nested = normalizeCanvasUndoReceipt(source.result.undo);
        if (nested) return nested;
    }
    return undefined;
}

/** 校验单条工具事件是否持有可执行 CAS 撤销的有效回执（64 位 hex 哈希、核心标识非空且尚未撤销）。 */
export function agentCanvasUndoTarget(event: CanvasAgentToolEvent): CanvasUndoReceipt | null {
    if (event.status !== "completed" || event.undoStatus === "undone") return null;
    return normalizeCanvasUndoReceipt(event.undo);
}

/** 判断目标步骤是否为同一 Run 内最新一条有效未撤销的画布突变（更早步骤由后续步骤覆盖，不展示可点撤销）。 */
export function isLatestUndoableStepInRun(
    target: CanvasUndoReceipt,
    runToolEvents?: readonly CanvasAgentToolEvent[],
): boolean {
    if (!runToolEvents || runToolEvents.length === 0) return true;
    let latestStepId: string | null = null;
    for (const item of runToolEvents) {
        const candidate = agentCanvasUndoTarget(item);
        if (candidate && candidate.runId === target.runId) {
            latestStepId = candidate.stepId;
        }
    }
    return latestStepId === null || latestStepId === target.stepId;
}

/** 按 stepId（及可选 runId）幂等标记工具事件为已撤销，不修改无匹配条目。 */
export function markToolEventsUndone(
    events: readonly CanvasAgentToolEvent[],
    stepId: string,
    runId?: string,
): CanvasAgentToolEvent[] {
    const targetStepId = stepId.trim();
    if (!targetStepId) return [...events];
    let changed = false;
    const next = events.map((item) => {
        const matchesStep = item.id === targetStepId || item.undo?.stepId === targetStepId;
        if (!matchesStep) return item;
        if (runId && item.undo?.runId && item.undo.runId !== runId) return item;
        if (item.undoStatus === "undone") return item;
        changed = true;
        return { ...item, undoStatus: "undone" as const };
    });
    return changed ? next : [...events];
}

/** 合并工具列表时单调保护已撤销状态，避免迟到的流式投影把已确认的 undone 回退为 applied。 */
export function preserveUndoneToolStatus(
    previous: readonly CanvasAgentToolEvent[] | undefined,
    next: readonly CanvasAgentToolEvent[] | undefined,
): CanvasAgentToolEvent[] | undefined {
    if (!next || !previous?.length) return next ? [...next] : next;
    const undoneIds = new Set<string>();
    for (const item of previous) {
        if (item.undoStatus === "undone") {
            undoneIds.add(item.id);
            if (item.undo?.stepId) undoneIds.add(item.undo.stepId);
        }
    }
    if (undoneIds.size === 0) return [...next];
    return next.map((item) => {
        if (item.undoStatus === "undone") return item;
        const matched = undoneIds.has(item.id) || (item.undo?.stepId ? undoneIds.has(item.undo.stepId) : false);
        return matched ? { ...item, undoStatus: "undone" as const } : item;
    });
}

/** 将单步画布撤销接口的 409 冲突与其他失败收敛为面向用户的清晰中文提示。 */
export function canvasUndoErrorMessage(error: unknown): { level: "warning" | "error"; text: string } {
    const reason = error && typeof error === "object" && typeof (error as { reason?: unknown }).reason === "string"
        ? (error as { reason: string }).reason
        : undefined;
    const message = error instanceof Error && error.message.trim() ? error.message.trim() : "";

    if (reason === "canvas_snapshot_conflict") {
        return { level: "warning", text: "画布已有后续修改，无法撤销此步骤，避免覆盖你的手工编辑" };
    }
    if (reason === "canvas_edit_lease_conflict") {
        return { level: "warning", text: "画布节点正在编辑中，请先结束编辑后再撤销" };
    }
    if (reason === "conflict") {
        return { level: "warning", text: message || "当前步骤暂不可撤销" };
    }
    return { level: "error", text: message || "撤销画布操作失败，请稍后重试" };
}
