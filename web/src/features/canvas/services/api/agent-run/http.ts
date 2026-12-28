import { apiBaseURL, apiDelete, apiGet, apiPost } from "@/shared/api/client";

import { parseAgentRunSnapshot, undoAgentCanvasStepResponseSchema } from "./schemas";
import type {
    AgentRunSnapshot,
    CreateCanvasAgentRunInput,
    UndoAgentCanvasStepInput,
    UndoAgentCanvasStepResult,
} from "./types";

const isRecord = (value: unknown): value is Record<string, unknown> =>
    Boolean(value) && typeof value === "object" && !Array.isArray(value);

async function parseSnapshotResponse(raw: unknown, missingMessage: string): Promise<AgentRunSnapshot> {
    const parsed = parseAgentRunSnapshot(raw);
    if (!parsed.ok) throw new Error(`${missingMessage}：${parsed.issue.message}`);
    return parsed.snapshot;
}

type CreateRunResponse = { run: AgentRunSnapshot; cursor: number };

/** 创建新的服务端 Agent Run，返回初始快照与事件流游标。 */
export async function createCanvasAgentRun(input: CreateCanvasAgentRunInput, signal?: AbortSignal) {
    const raw = await apiPost<unknown>(`${apiBaseURL}/agent/runs`, input, signal);
    if (!isRecord(raw) || !isRecord(raw.run) || typeof raw.cursor !== "number" || !Number.isSafeInteger(raw.cursor) || raw.cursor < 0) {
        throw new Error("创建 Agent Run 响应缺少有效的 run/cursor");
    }
    const run = await parseSnapshotResponse(raw.run, "创建 Agent Run 返回无效快照");
    return { run, cursor: raw.cursor } satisfies CreateRunResponse;
}

/** 读取指定 Agent Run 的权威快照（含可选版本化投影）。 */
export async function getCanvasAgentRun(runId: string, signal?: AbortSignal) {
    const raw = await apiGet<unknown>(`${apiBaseURL}/agent/runs/${encodeURIComponent(runId)}`, undefined, signal);
    return parseSnapshotResponse(raw, "Agent Run 快照无效");
}

/** 取消正在运行或等待中的 Agent Run，返回权威终态快照。 */
export async function cancelCanvasAgentRun(runId: string, signal?: AbortSignal) {
    const raw = await apiPost<unknown>(`${apiBaseURL}/agent/runs/${encodeURIComponent(runId)}/cancel`, {}, signal);
    if (!isRecord(raw)) throw new Error("取消 Agent Run 响应格式无效");
    const run = await parseSnapshotResponse(raw.run, "取消 Agent Run 返回无效快照");
    return { run };
}

/** 对指定 Agent Run 的单个画布写操作执行双哈希 CAS 精准撤销。 */
export async function undoAgentCanvasStep(
    runId: string,
    body: UndoAgentCanvasStepInput,
    signal?: AbortSignal,
): Promise<UndoAgentCanvasStepResult> {
    const raw = await apiPost<unknown>(
        `${apiBaseURL}/agent/runs/${encodeURIComponent(runId)}/undo`,
        body,
        signal,
    );
    const parsed = undoAgentCanvasStepResponseSchema.safeParse(raw);
    if (!parsed.success) {
        throw new Error("撤销画布步骤响应格式无效");
    }
    return parsed.data;
}

type DeleteCanvasAgentConversationResult = {
    projectId: string;
    conversationId: string;
    deletedRuns: number;
};

/** 删除服务端会话：按账号/画布/会话归属取消活跃 Run 并清理会话持久化数据；未决收费尝试返回 409，已删除 ID 不可复用。 */
export async function deleteCanvasAgentConversation(projectId: string, conversationId: string, signal?: AbortSignal) {
    const query = new URLSearchParams({ projectId });
    return apiDelete<DeleteCanvasAgentConversationResult>(
        `${apiBaseURL}/agent/conversations/${encodeURIComponent(conversationId)}?${query.toString()}`,
        signal,
    );
}
