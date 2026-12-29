import { LoaderCircle } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";

const STEP_STATE_LABELS: Record<string, string> = {
    blocked: "等待前置步骤",
    ready: "待执行",
    waiting_approval: "待审批",
    claimed: "进行中",
    running: "进行中",
    unconfirmed: "待核对",
    failed: "失败",
    completed: "已完成",
    rejected: "已拒绝",
    cancelled: "已取消",
    expired: "已过期",
    invalidated: "已失效",
    undone: "已撤销",
    closed: "已关闭",
};

const CLOSED_STEP_STATES = new Set(["completed", "cancelled", "rejected", "undone", "closed"]);

function checkpointSummary(checkpoint?: NonNullable<CanvasAgentWork["checkpoint"]>) {
    if (!checkpoint) return "";
    const parts = [`画布版本 ${checkpoint.canvasRevision}`];
    if (checkpoint.pendingTodos?.length) parts.push(`待办 ${checkpoint.pendingTodos.length}`);
    if (checkpoint.unansweredForms?.length) parts.push(`待答表单 ${checkpoint.unansweredForms.length}`);
    if (checkpoint.taskIds?.length) parts.push(`关联任务 ${checkpoint.taskIds.length}`);
    return parts.join(" · ");
}

/** 执行进度：仅存在未完成步骤时显示，默认收成一行；表单/审批出现时不再重复堆叠等待文案。 */
export function CanvasInteractionProgress({
    work,
    pending,
    error,
    onAcknowledge,
}: {
    work: CanvasAgentWork;
    pending: boolean;
    error?: Error | null;
    onAcknowledge: (stepId: string) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const steps = work.steps || [];
    const activeSteps = steps.filter((step) => !CLOSED_STEP_STATES.has(step.state));
    if (!activeSteps.length) return null;
    const completed = steps.filter((step) => step.state === "completed").length;
    const adviceSteps = steps.filter((step) => step.stage === "advice" && step.state === "ready");
    const checkpoint = checkpointSummary(work.checkpoint);
    return (
        <div className="space-y-1 text-xs" style={{ color: theme.node.text }}>
            <details className="group">
                <summary className="flex w-fit cursor-pointer list-none items-center gap-1 text-xs leading-5 marker:content-none" style={{ color: theme.node.muted }}>
                    <span className="inline-block transition-transform group-open:rotate-90 motion-reduce:transition-none" aria-hidden="true">›</span>
                    <span>执行进度 {completed}/{steps.length}</span>
                    {activeSteps[0] ? <span className="truncate opacity-80">· {activeSteps[0].title}</span> : null}
                </summary>
                <div className="mt-1 space-y-1">
                    {steps.map((step) => (
                        <div key={step.id} className="flex items-center gap-2 py-0.5 text-[12px]">
                            <span className="min-w-0 flex-1 truncate">{step.title}</span>
                            <span className="shrink-0" style={{ color: theme.node.muted }}>
                                {step.stage === "advice" && step.state === "ready" ? "建议待确认" : STEP_STATE_LABELS[step.state] || step.state}
                            </span>
                        </div>
                    ))}
                    {checkpoint ? <div className="text-[11px]" style={{ color: theme.node.muted }}>{checkpoint}</div> : null}
                </div>
            </details>
            {adviceSteps.map((step) => (
                <div key={step.id} className="flex items-center gap-2 text-[12px]">
                    <span className="min-w-0 flex-1 truncate" style={{ color: theme.node.muted }}>建议：{step.title}</span>
                    <button
                        type="button"
                        className="inline-flex h-8 shrink-0 items-center justify-center rounded-md px-2.5 text-xs font-medium disabled:opacity-50"
                        style={{ background: theme.node.text, color: theme.canvas.background }}
                        disabled={pending}
                        onClick={() => onAcknowledge(step.id)}
                    >
                        {pending ? <LoaderCircle className="size-3 animate-spin motion-reduce:animate-none" /> : "确认建议"}
                    </button>
                </div>
            ))}
            {error ? <p role="alert" className="text-xs text-red-500">{error.message}</p> : null}
        </div>
    );
}
