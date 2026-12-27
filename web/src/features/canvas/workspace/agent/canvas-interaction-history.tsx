import { useState } from "react";
import { ChevronRight, RotateCcw } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAgentToolEvent, CanvasAssistantMessage } from "@/shared/types/canvas";
import { interactionHistory } from "./canvas-interaction-projection";
import type { CanvasInteractionController } from "./use-canvas-interaction";

/** 组合已投影的历史与当前会话命令。 */
export function projectInteractionHistory(controller: CanvasInteractionController, messages: readonly CanvasAssistantMessage[]) {
    return { ...interactionHistory(controller, messages), submit: controller.submitDecision, busy: controller.approvalBusy, unknown: controller.decisionUnknown, recheck: controller.recheckDecision };
}

export type InteractionHistory = ReturnType<typeof projectInteractionHistory>;

function Receipt({ history, receipt }: { history: InteractionHistory; receipt: InteractionHistory["receipts"][number] }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [error, setError] = useState("");
    const { target, label, tool, messageId, approvalId } = receipt;
    const isFailed = label.includes("失败") || label.includes("拒绝") || label.includes("取消");
    return (
        <div
            className="flex flex-wrap items-center justify-between gap-2 py-0.5 text-xs leading-5"
            data-approval-receipt={approvalId}
        >
            <div className="flex min-w-0 items-center gap-1.5">
                <span
                    aria-hidden="true"
                    className={`size-1.5 shrink-0 rounded-full ${isFailed ? "bg-red-500/80" : "bg-emerald-500/70"}`}
                />
                <span className="truncate" style={{ color: theme.node.text }}>
                    {!messageId ? <span className="opacity-85">{tool}</span> : null}
                    {!messageId ? <span className="opacity-45"> · </span> : null}
                    <span className="opacity-60">{label}</span>
                </span>
            </div>
            {target ? (
                <button
                    type="button"
                    disabled={history.busy}
                    className="inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] opacity-75 transition hover:bg-foreground/[0.06] hover:opacity-100 disabled:opacity-40"
                    style={{ color: theme.node.text }}
                    onClick={() => {
                        setError("");
                        void (history.unknown ? history.recheck() : history.submit(target)).catch((cause) => setError(cause instanceof Error ? cause.message : "撤销失败"));
                    }}
                >
                    <RotateCcw className="size-3" aria-hidden="true" />
                    <span>{history.unknown ? "重新核对" : "撤销此次画布修改"}</span>
                </button>
            ) : null}
            {error ? <span role="alert" className="w-full text-[11px] text-red-500">{error}</span> : null}
        </div>
    );
}

/** 在消息滚动区以极简无框折叠行展示历史回执，视觉与 RunActivity 时间线保持一致，平时不抢主视野。 */
export function CanvasInteractionHistory({ history, messageId, event }: { history: InteractionHistory; messageId?: string; event?: CanvasAgentToolEvent }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const form = !messageId ? history.answer : undefined;
    const receipts = history.receipts.filter((receipt) => receipt.messageId === messageId && (!event || (event.id === receipt.callId && event.approvalId === receipt.approvalId)));
    if (!form && !receipts.length) return null;
    const rows = receipts.map((receipt, index) => <Receipt key={`${receipt.approvalId}:${receipt.target?.digest}:${index}`} receipt={receipt} history={history} />);

    if (messageId) {
        return (
            <div className="mt-1 space-y-0.5 text-xs" data-interaction-history>
                {rows}
            </div>
        );
    }

    const summaryClass = "w-fit cursor-pointer list-none select-none py-0.5 text-xs opacity-60 transition-opacity hover:opacity-100 [&::-webkit-details-marker]:hidden";

    return (
        <div className="mt-1.5 space-y-1 text-xs" style={{ color: theme.node.muted }} data-interaction-history>
            {form ? (
                <details key={`${form.id}:${form.version}`} className="group/form" data-form-state={form.state}>
                    <summary className={summaryClass}>
                        <span className="inline-flex items-center gap-1 whitespace-nowrap">
                            <ChevronRight className="size-3.5 shrink-0 transition-transform duration-150 group-open/form:rotate-90" aria-hidden="true" />
                            <span>{form.state === "answered" ? "回答已保存 · 查看回答" : form.state === "rejected" ? "已跳过问题" : "问题已过期"}</span>
                        </span>
                    </summary>
                    <div className="border-foreground/12 ms-1.5 mt-1 space-y-1 border-s ps-3 text-xs leading-5" style={{ color: theme.node.text }}>
                        {form.fields.map((field) => {
                            const value = form.answers?.[field.id];
                            if (value == null) return null;
                            return (
                                <div key={field.id} className="break-words opacity-80">
                                    {field.label}：{Array.isArray(value) ? value.join("、") : String(value)}
                                </div>
                            );
                        })}
                    </div>
                </details>
            ) : null}
            {receipts.length ? (
                <details className="group/approvals" data-approval-history>
                    <summary className={summaryClass}>
                        <span className="inline-flex items-center gap-1 whitespace-nowrap">
                            <ChevronRight className="size-3.5 shrink-0 transition-transform duration-150 group-open/approvals:rotate-90" aria-hidden="true" />
                            <span>审批记录（{receipts.length}）{receipts.some((item) => item.target) ? " · 可撤销" : ""}</span>
                        </span>
                    </summary>
                    <div className="border-foreground/12 ms-1.5 mt-1 space-y-0.5 border-s ps-3">
                        {rows}
                    </div>
                </details>
            ) : null}
        </div>
    );
}
