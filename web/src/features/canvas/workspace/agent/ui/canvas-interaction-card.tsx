import { useEffect, useState } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAgentActionDecision } from "@/features/canvas/types/canvas-agent-work";
import type { CanvasApprovalCardModel } from "../core/canvas-approval-policy";
import { CanvasInteractionApproval } from "./canvas-interaction-approval";
import { CanvasInteractionForm } from "./canvas-interaction-form";
import { CanvasInteractionProgress } from "./canvas-interaction-progress";
import type { CanvasInteractionController } from "../hooks/use-canvas-interaction";

import { fixedInteraction } from "../core/canvas-interaction-projection";

export function CanvasInteractionCard({ controller, onDecide, onResync = controller.resync, onFocusNode }: {
    controller: CanvasInteractionController;
    onDecide: (model: CanvasApprovalCardModel, decision: CanvasAgentActionDecision, reason?: string) => void | Promise<void>;
    onResync?: () => void | Promise<void>;
    onFocusNode?: (nodeId: string) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [activeCardIndex, setActiveCardIndex] = useState(0);
    const scopeKey = `${controller.scope.projectId}:${controller.scope.conversationId}:${controller.scope.runtime}`;

    useEffect(() => {
        setActiveCardIndex(0);
    }, [scopeKey]);

    const { visible, cards, form, steps, review } = fixedInteraction(controller);
    if (!visible) return null;

    const clampedIndex = cards.length ? Math.min(activeCardIndex, cards.length - 1) : 0;
    const activeCard = cards[clampedIndex];

    return (
        <section
            className="[scrollbar-gutter:stable] mx-2.5 mb-2 max-h-[68%] shrink-0 space-y-2 overflow-y-auto rounded-xl border p-2.5 text-xs shadow-sm"
            style={{
                borderColor: theme.node.stroke,
                background: theme.toolbar.panel,
                color: theme.node.text,
            }}
            aria-label="Agent 交互"
            data-canvas-interaction-host
            onWheelCapture={(event) => event.stopPropagation()}
        >
            <span role="status" aria-live="polite" className="sr-only">{activeCard?.summary || (form ? "需要你的回答" : steps[0]?.title)}</span>
            {steps.length && controller.work ? <CanvasInteractionProgress work={{ version: controller.work.version, steps }}
                pending={controller.acknowledgePending} error={controller.acknowledgeError}
                onAcknowledge={(id) => { void controller.acknowledge(id).catch(() => undefined); }} /> : null}
            {review ? (
                <div role="status" className="flex flex-wrap items-center justify-between gap-2 rounded-xl px-2.5 py-1.5 text-xs" style={{ background: `color-mix(in srgb, ${theme.node.text} 4%, transparent)` }}>
                    <span>{review}</span>
                    <button type="button" className="shrink-0 font-medium underline underline-offset-2" onClick={() => { void Promise.resolve(onResync()).catch(() => undefined); }}>重新同步</button>
                </div>
            ) : null}
            {form ? <CanvasInteractionForm key={`${controller.waiting?.id}:${form.id}:${form.version}`} projectId={controller.scope.projectId}
                form={form} pending={controller.answerPending} error={controller.answerError}
                onSubmit={(answers) => controller.submitAnswers({ answers })}
                onReject={() => controller.submitAnswers({ reject: true, reason: "用户跳过当前问题" }).catch(() => undefined)} /> : null}
            {cards.length > 1 ? (
                <div className="flex items-center justify-between px-1 text-[11px]" style={{ color: theme.node.muted }}>
                    <span>待确认操作 {clampedIndex + 1} / {cards.length}</span>
                    <div className="flex items-center gap-1">
                        <button
                            type="button"
                            aria-label="上一项待确认"
                            disabled={clampedIndex <= 0}
                            onClick={() => setActiveCardIndex((index) => Math.max(0, index - 1))}
                            className="inline-flex size-6 items-center justify-center rounded-md border disabled:opacity-35"
                            style={{ borderColor: theme.node.stroke }}
                        >
                            <ChevronLeft className="size-3.5" aria-hidden="true" />
                        </button>
                        <button
                            type="button"
                            aria-label="下一项待确认"
                            disabled={clampedIndex >= cards.length - 1}
                            onClick={() => setActiveCardIndex((index) => Math.min(cards.length - 1, index + 1))}
                            className="inline-flex size-6 items-center justify-center rounded-md border disabled:opacity-35"
                            style={{ borderColor: theme.node.stroke }}
                        >
                            <ChevronRight className="size-3.5" aria-hidden="true" />
                        </button>
                    </div>
                </div>
            ) : null}
            {activeCard ? (
                <CanvasInteractionApproval
                    key={`${activeCard.kind}:${activeCard.card.approval.approvalId}:${activeCard.card.intent.version}`}
                    model={activeCard}
                    projectId={controller.scope.projectId}
                    pending={controller.approvalBusy}
                    decisionUnknown={controller.decisionUnknown}
                    decisionUnknownReason={controller.decisionUnknownReason}
                    onDecide={onDecide}
                    onRequote={controller.requote}
                    onRecheck={controller.recheckDecision}
                    onResync={onResync}
                    onAllowSessionAuto={controller.enableSessionAutoPermission}
                    onFocusNode={onFocusNode}
                />
            ) : null}
        </section>
    );
}
