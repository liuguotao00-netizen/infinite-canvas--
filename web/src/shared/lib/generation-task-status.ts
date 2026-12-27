/** 唯一生成运行时四态归约。 */
export type GenerationRuntimeStatus = "loading" | "success" | "error" | "stopped";

const COMPLETED_STATUSES = ["completed", "complete", "done", "succeeded", "success"];
const FAILED_STATUSES = ["failed", "fail", "error"];
const STOPPED_STATUSES = ["stopped", "stopping", "cancelled", "canceled"];

export function generationTaskCompletedStatus(status?: string) {
    return COMPLETED_STATUSES.includes((status || "").toLowerCase());
}

/** 只有明确失败才是 failed；cancelled/stopped 归为 stopped，不再被当作失败写错误节点。 */
export function generationTaskFailedStatus(status?: string) {
    return FAILED_STATUSES.includes((status || "").toLowerCase());
}

export function generationTaskStoppedStatus(status?: string) {
    return STOPPED_STATUSES.includes((status || "").toLowerCase());
}

/** 非终态（含 queued/running/pending/processing 等未知进行中状态）统一视为活跃状态。 */
function generationTaskActiveStatus(status?: string) {
    return !generationTaskCompletedStatus(status) && !generationTaskFailedStatus(status) && !generationTaskStoppedStatus(status);
}

export function generationTaskTerminalStatus(status?: string) {
    return !generationTaskActiveStatus(status);
}

/** 服务端任务状态统一归约为四态；未知/进行中状态一律视为 loading。 */
export function classifyGenerationRuntimeStatus(status?: string): GenerationRuntimeStatus {
    const normalized = (status || "").toLowerCase();
    if (COMPLETED_STATUSES.includes(normalized)) return "success";
    if (STOPPED_STATUSES.includes(normalized)) return "stopped";
    if (FAILED_STATUSES.includes(normalized)) return "error";
    return "loading";
}

/** 工作台日志的中文展示状态统一映射到 runtime 四态，避免各页面各自维护状态集合。 */
export function workbenchLogRuntimeStatus(status?: string): GenerationRuntimeStatus {
    if (status === "成功") return "success";
    if (status === "失败") return "error";
    if (status === "停止中" || status === "已停止") return "stopped";
    return "loading";
}

/** 工作台日志是否处于已停止/停止中状态。 */
export function workbenchLogStoppedStatus(status?: string) {
    return status === "停止中" || status === "已停止";
}

/** 仍可轮询拉取终态的等待中日志（不含停止中）。 */
export function workbenchLogPollableStatus(status?: string) {
    return status === "生成中";
}

export function workbenchLogStoppingStatus(status?: string) {
    return status === "停止中";
}
