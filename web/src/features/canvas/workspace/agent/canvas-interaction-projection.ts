import type { CanvasAssistantMessage } from "@/shared/types/canvas";
import type { CanvasAgentActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import { canvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import type { CanvasApprovalResolution, CanvasApprovalScope } from "./canvas-approval-policy";

type InteractionFacts = {
    scope: CanvasApprovalScope;
    resolution: CanvasApprovalResolution;
    work?: CanvasAgentWork;
    actions: readonly CanvasAgentActionCard[];
    workError?: Error | null;
    actionsError?: Error | null;
};

/** 当前仍在等待但证据不完整时只允许同步，终态和恢复过程不再占用固定区。 */
export function fixedInteraction({ scope, resolution, work, actions, workError, actionsError }: InteractionFacts) {
    const waiting = work?.waiting;
    const active = waiting?.status === "waiting" && waiting.runtime === scope.runtime;
    const failed = Boolean(workError || actionsError);
    const cards = failed ? [] : resolution.cards.filter((card) => card.kind === "recoverable" || card.kind === "resumable");
    if (!failed && active && resolution.pending?.identity && resolution.status === "ready") cards.unshift(resolution.pending);
    const form = !failed && active && resolution.canAnswerForm ? work?.form : undefined;
    const steps = workError ? [] : work?.steps?.filter((step) => step.stage === "advice" && step.state === "ready" && !step.acknowledgedAt) ?? [];
    const processed = active && (waiting.kind === "approval"
        ? actions.some(({ approval, intent }) => intent.runtime === scope.runtime && intent.projectId === scope.projectId && intent.conversationId === scope.conversationId
            && intent.runId === waiting.runId && intent.callId === waiting.callId && approval.approvalId === waiting.formId && approval.state !== "pending")
        : work?.form?.id === waiting.formId && work.form.version === waiting.formVersion && work.form.state !== "waiting_input");
    const review = active && !processed && !form && !cards.some((card) => card.kind === "pending") && resolution.blockedCode !== "run_terminal"
        ? failed ? "等待信息读取失败，请重新同步" : resolution.blockedReason || "等待信息不一致，请重新同步" : undefined;
    return { visible: Boolean(scope.account && (form || cards.length || steps.length || review)), cards, form, steps, review };
}

const decisions: Record<string, string> = {
    approved: "已批准", rejected: "已拒绝", expired: "审批已过期", invalidated: "审批已失效", cancelled: "已取消", superseded_by_node: "已由节点接管",
};
const results: Record<string, string> = { completed: "已完成", undone: "已撤销", failed: "执行失败", closed: "已关闭" };

/** Codex 的平台 Run 键不等于消息 ID；只有审批、工具、调用唯一匹配才内联，API 另校验 Run。 */
function receiptHost(messages: readonly CanvasAssistantMessage[], { intent, approval }: CanvasAgentActionCard) {
    if (!intent.callId || !approval.approvalId || !intent.tool) return;
    const matches = messages.filter((message) => message.role === "assistant"
        && (intent.runtime === "external" || Boolean(intent.runId && message.runId === intent.runId))
        && message.toolEvents?.some((event) => event.id === intent.callId && event.name === intent.tool && event.approvalId === approval.approvalId));
    const host = matches.length === 1 ? matches[0] : undefined;
    if (host?.toolEvents?.filter((event) => event.id === intent.callId).length !== 1) return;
    return host.activityTimeline?.some((part) => part.kind === "tool" && part.callId === intent.callId) ? host.id : undefined;
}

/** 历史只投影已处理事实；冻结原授权的作用域和版本，点击时由命令复核。 */
export function interactionHistory({ scope, resolution, actions, work, workError, actionsError }: InteractionFacts, messages: readonly CanvasAssistantMessage[]) {
    const receipts = actions.flatMap((card) => {
        const { intent, approval, attempt } = card;
        if (!scope.account || intent.projectId !== scope.projectId || intent.conversationId !== scope.conversationId || intent.runtime !== scope.runtime || !Object.hasOwn(decisions, approval.state)) return [];
        const canUndo = !workError && !actionsError && resolution.cards.some((model) => model.kind === "undoable" && model.card === card);
        const { runId, callId, version, digest, tool } = intent;
        const title = canvasAgentToolPresentation(tool).title;
        return [{
            messageId: receiptHost(messages, card), callId, approvalId: approval.approvalId,
            label: [decisions[approval.state], results[attempt.state], approval.reason].filter(Boolean).join(" · "),
            tool: title === tool ? "画布操作" : title,
            target: canUndo ? { purpose: "undo" as const, ...scope, approvalId: approval.approvalId, runId, callId, version, digest, tool } : undefined,
        }];
    });
    const form = work?.form;
    const answer = scope.account && form && (!work?.waiting || work.waiting.runtime === scope.runtime) && ["answered", "rejected", "expired"].includes(form.state) ? form : undefined;
    return { receipts, answer };
}
