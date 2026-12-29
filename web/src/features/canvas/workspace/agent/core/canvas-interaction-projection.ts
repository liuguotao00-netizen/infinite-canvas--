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
    // 只有 approval / form 属于需要用户操作的交互等待；media / media_batch 为后台异步生成等待，不得误报「等待信息不一致」。
    const interactiveWaiting = waiting?.kind === "approval" || waiting?.kind === "form";
    const active = waiting?.status === "waiting" && waiting.runtime === scope.runtime && interactiveWaiting;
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

/** 寻找审批回执对应的唯一工具行宿主：优先同 Run 严格匹配，工具终态未重复带 approvalId 时按唯一 callId + tool 回退归位。 */
function receiptHost(messages: readonly CanvasAssistantMessage[], { intent, approval }: CanvasAgentActionCard) {
    if (!intent.callId || !approval.approvalId || !intent.tool) return;
    const matchTool = (event: NonNullable<CanvasAssistantMessage["toolEvents"]>[number], strictApproval: boolean) =>
        event.id === intent.callId
        && event.name === intent.tool
        && (strictApproval ? event.approvalId === approval.approvalId : (!event.approvalId || event.approvalId === approval.approvalId));

    const findUnique = (requireSameRun: boolean, strictApproval: boolean) => {
        const matches = messages.filter((message) =>
            message.role === "assistant"
            && (!requireSameRun || intent.runtime === "external" || Boolean(intent.runId && message.runId === intent.runId))
            && message.toolEvents?.some((event) => matchTool(event, strictApproval)),
        );
        if (matches.length !== 1) return undefined;
        const host = matches[0]!;
        if (host.toolEvents?.filter((event) => event.id === intent.callId).length !== 1) return undefined;
        return host.id;
    };

    return findUnique(true, true) ?? findUnique(true, false) ?? findUnique(false, true) ?? findUnique(false, false);
}

/** 寻找表单回执（已回答/已跳过/已过期）对应的原 `present_choices` 工具行，避免回执倒挂在对话末尾。 */
function formAnswerHost(
    messages: readonly CanvasAssistantMessage[],
    work: CanvasAgentWork | undefined,
    form: NonNullable<CanvasAgentWork["form"]>,
): { messageId: string; callId: string } | undefined {
    const candidateCallIds = new Set<string>();
    if (work?.waiting?.kind === "form" && work.waiting.formId === form.id && work.waiting.callId) {
        candidateCallIds.add(work.waiting.callId);
    }
    for (const waiting of work?.checkpoint?.waitingCalls || []) {
        if (waiting.formId === form.id && waiting.callId) candidateCallIds.add(waiting.callId);
    }

    const assistantMessages = messages.filter((message) => message.role === "assistant" && message.toolEvents?.length);

    // 1. 优先按权威 waiting/checkpoint 的 callId 精确归位
    if (candidateCallIds.size) {
        for (let i = assistantMessages.length - 1; i >= 0; i -= 1) {
            const message = assistantMessages[i]!;
            const event = message.toolEvents?.find((item) => candidateCallIds.has(item.id) && item.name === "present_choices");
            if (event) return { messageId: message.id, callId: event.id };
        }
    }

    // 2. 其次按工具事件上的 formId 精确归位
    for (let i = assistantMessages.length - 1; i >= 0; i -= 1) {
        const message = assistantMessages[i]!;
        const event = message.toolEvents?.find((item) => item.name === "present_choices" && item.formId === form.id);
        if (event) return { messageId: message.id, callId: event.id };
    }

    // 3. 兜底归位至最近一条已结束的 present_choices 工具调用
    for (let i = assistantMessages.length - 1; i >= 0; i -= 1) {
        const message = assistantMessages[i]!;
        const events = message.toolEvents || [];
        for (let j = events.length - 1; j >= 0; j -= 1) {
            const event = events[j]!;
            if (event.name === "present_choices" && event.status !== "running") {
                return { messageId: message.id, callId: event.id };
            }
        }
    }

    return undefined;
}

/** 历史只投影已处理的审批与表单事实（单步画布撤销统一由 CanvasToolCall 行内按钮承载）。 */
export function interactionHistory({ scope, actions, work }: InteractionFacts, messages: readonly CanvasAssistantMessage[]) {
    const receipts = actions.flatMap((card) => {
        const { intent, approval, attempt } = card;
        if (!scope.account || intent.projectId !== scope.projectId || intent.conversationId !== scope.conversationId || intent.runtime !== scope.runtime || !Object.hasOwn(decisions, approval.state)) return [];
        const { callId, tool } = intent;
        const title = canvasAgentToolPresentation(tool).title;
        return [{
            messageId: receiptHost(messages, card),
            callId,
            approvalId: approval.approvalId,
            label: [decisions[approval.state], results[attempt.state], approval.reason].filter(Boolean).join(" · "),
            tool: title === tool ? "画布操作" : title,
        }];
    });
    const form = work?.form;
    const answer = scope.account && form && (!work?.waiting || work.waiting.runtime === scope.runtime) && ["answered", "rejected", "expired"].includes(form.state) ? form : undefined;
    const answerHost = answer ? formAnswerHost(messages, work, answer) : undefined;
    return { receipts, answer, answerHost };
}
