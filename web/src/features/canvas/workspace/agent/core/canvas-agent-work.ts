import type { CanvasWorkWaiting } from "@/features/canvas/types/canvas-agent-work";

export type { CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
export { fetchAgentWork } from "@/features/canvas/services/api/agent-control";

/** 等待调用状态的中文可继续/进行中提示，供工作卡片与测试共用。 */
export function workWaitingStatusLabel(waiting: CanvasWorkWaiting | null | undefined, formState?: string): string {
    if (!waiting) return "";
    const isApproval = waiting.kind === "approval";
    const isMedia = waiting.kind === "media" || waiting.kind === "media_batch";
    switch (waiting.status) {
        case "waiting":
            if (isMedia) return "等待媒体生成完成，完成后将自动继续";
            return isApproval ? "等待审批确认，处理后将自动继续原调用" : "等待表单回答，提交或拒绝后自动继续原调用";
        case "ready":
            if (isMedia) return "媒体任务已完成，可继续原调用";
            if (isApproval) return "审批已处理，可继续原调用";
            return formState === "rejected" ? "已提交拒绝结果，可继续原调用" : "答案已提交，可继续原调用";
        case "resuming":
            if (isMedia) return "媒体任务已完成，正在恢复原调用";
            return `${isApproval ? "审批" : "答案"}已提交，正在恢复原调用`;
        case "resumed":
            return "原调用已携带真实结果继续";
        case "expired":
            if (isMedia) return "等待媒体生成已超时，原调用已停止";
            return isApproval ? "审批已过期，原调用已停止" : "等待表单已过期，原调用已停止";
        case "cancelled":
            return "等待调用已取消";
        default:
            return waiting.status;
    }
}
