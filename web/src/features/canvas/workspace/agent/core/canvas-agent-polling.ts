import type { CanvasAgentActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";

/** 有待处理事项时的短间隔（毫秒）：用户正在等待审批/回答/任务推进，需要及时感知服务端变化。 */
export const AGENT_WORK_ACTIVE_POLL_MS = 4000;
export const AGENT_ACTIONS_ACTIVE_POLL_MS = 5000;
/** 空闲时的兜底间隔：正常由 SSE 事件与提交后失效驱动刷新，这里只覆盖事件断线与跨设备变化。 */
export const AGENT_IDLE_POLL_MS = 30_000;

const ACTIVE_WAITING_STATUSES = new Set(["waiting", "ready", "resuming"]);
const ACTIVE_ATTEMPT_STATES = new Set(["waiting", "ready", "claimed", "unconfirmed"]);

/** 工作快照里是否存在仍需前端跟进的事项（等待调用、待答表单、未确认的建议步骤）。 */
export function hasActiveAgentWork(work: CanvasAgentWork | null | undefined): boolean {
    if (!work) return false;
    if (work.waiting && ACTIVE_WAITING_STATUSES.has(work.waiting.status)) return true;
    if (work.form?.state === "waiting_input") return true;
    return Boolean(work.steps?.some((step) => step.stage === "advice" && step.state === "ready" && !step.acknowledgedAt));
}

/** 审批列表里是否存在待批准、或已批准但执行结果尚未收敛的卡片；终态历史不再触发轮询。 */
export function hasActiveAgentActions(actions: readonly CanvasAgentActionCard[] | null | undefined): boolean {
    if (!actions?.length) return false;
    return actions.some(({ approval, attempt }) => approval.state === "pending"
        || (approval.state === "approved" && ACTIVE_ATTEMPT_STATES.has(attempt.state)));
}

/** TanStack Query 的 refetchInterval：空闲退到低频兜底，有活动保持短间隔。 */
export function agentPollInterval(active: boolean, activeMs: number): number {
    return active ? activeMs : AGENT_IDLE_POLL_MS;
}

/** 活动任务列表退避：有任务保持 10s，空闲 30s，仍保留窗口聚焦与提交后失效刷新。 */
export const TASKS_ACTIVE_POLL_MS = 10_000;
export const TASKS_IDLE_POLL_MS = 30_000;
