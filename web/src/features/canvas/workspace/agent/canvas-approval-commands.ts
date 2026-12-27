import { decideAgentAction, requoteAgentAction } from "@/features/canvas/services/api/agent-control";
import type {
    CanvasAgentActionCard as ActionCard,
    CanvasAgentRequoteInput,
    CanvasAgentWork,
} from "@/features/canvas/types/canvas-agent-work";
import {
    isCanvasApprovalStageEqual,
    pendingActionBlockedReason,
    resolveCanvasInteraction,
    type CanvasApprovalCardModel,
    type CanvasApprovalRunProjection,
    type CanvasApprovalScope,
    type CanvasApprovalStageIdentity,
} from "./canvas-approval-policy";

/**
 * 审批业务命令：只接收已冻结的阶段身份或已选中的当前卡片，并读取最新业务事实复核。
 * 此层不包含 JSX、Runtime 查找或缓存管理；任何过期、跨范围或不一致阶段都零请求拒绝。
 */

export type CanvasApprovalFacts = {
    account?: string;
    projectId: string;
    conversationId: string;
    work?: CanvasAgentWork | null;
    actions?: readonly ActionCard[] | null;
    run?: CanvasApprovalRunProjection | null;
};

type CanvasApprovalFirstDecision = {
    purpose: "first";
    identity: CanvasApprovalStageIdentity;
    decision: "approved" | "rejected";
    reason?: string;
};

type CanvasApprovalFollowUpCommand = {
    purpose: "resume" | "observe";
    approvalId: string;
};

/** 从所见回执冻结撤销目标。Codex 的 runId 只来自服务端 intent，不从消息猜测。 */
export function undoRequest(scope: CanvasApprovalScope, card: ActionCard) {
    const { runId, callId, version, digest, tool } = card.intent;
    return { purpose: "undo" as const, ...scope, approvalId: card.approval.approvalId, runId, callId, version, digest, tool };
}

export type CanvasApprovalCommandRequest = CanvasApprovalFirstDecision | CanvasApprovalFollowUpCommand | ReturnType<typeof undoRequest>;

type CanvasApprovalSubmitInput = {
    scope: CanvasApprovalScope;
    request: CanvasApprovalCommandRequest;
    readFacts: () => CanvasApprovalFacts;
};

function assertScope(input: CanvasApprovalSubmitInput, facts: CanvasApprovalFacts) {
    const { scope } = input;
    if (!scope.account || facts.account !== scope.account) throw new Error("账号已切换，请重新确认");
    if (facts.projectId !== scope.projectId || facts.conversationId !== scope.conversationId) {
        throw new Error("会话范围已切换，请重新确认");
    }
}

function resolveCurrent(input: CanvasApprovalSubmitInput, facts: CanvasApprovalFacts) {
    return resolveCanvasInteraction({
        scope: input.scope,
        work: facts.work,
        actions: facts.actions,
        run: facts.run,
    });
}

function requireFollowUp(resolution: ReturnType<typeof resolveCanvasInteraction>, kind: CanvasApprovalCardModel["kind"], approvalId: string) {
    const model = resolution.cards.find((item) => item.card.approval.approvalId === approvalId && item.kind === kind);
    if (!model || !model.canApprove) throw new Error(kind === "resumable" ? "当前没有可继续的已批准操作" : kind === "recoverable" ? "当前操作无需核对或状态已变化" : "当前画布操作不可撤销");
    return model;
}

/** 提交一次首次批准或继续/核对/撤销命令；同键重放始终使用 `${approvalId}:${decision}`。 */
export async function submitCanvasApproval(input: CanvasApprovalSubmitInput): Promise<ActionCard> {
    const facts = input.readFacts();
    assertScope(input, facts);
    const { scope, request } = input;
    const resolution = resolveCurrent(input, facts);

    if (request.purpose === "first") {
        const { identity, decision } = request;
        if (identity.projectId !== scope.projectId || identity.conversationId !== scope.conversationId || identity.runtime !== scope.runtime || (identity.account ?? undefined) !== (scope.account ?? undefined)) {
            throw new Error("审批不属于当前会话，无法提交");
        }
        if (resolution.status !== "ready" || !resolution.pending || !isCanvasApprovalStageEqual(resolution.pending.identity, identity)) {
            throw new Error(resolution.blockedReason || "审批阶段已变化，请重新同步后确认");
        }
        const blocked = pendingActionBlockedReason(resolution.pending, decision);
        if (blocked) throw new Error(blocked);
        return decideAgentAction({
            projectId: scope.projectId,
            conversationId: scope.conversationId,
            approvalId: identity.approvalId,
            version: identity.version,
            digest: identity.digest,
            idempotencyKey: `${identity.approvalId}:${decision}`,
            decision,
            reason: request.reason ?? "",
        });
    }

    const { approvalId, purpose } = request;
    const kind = purpose === "resume" ? "resumable" : purpose === "observe" ? "recoverable" : "undoable";
    const model = requireFollowUp(resolution, kind, approvalId);
    if (request.purpose === "undo") {
        const current = undoRequest(scope, model.card);
        if (current.account !== request.account || current.projectId !== request.projectId || current.conversationId !== request.conversationId
            || current.runtime !== request.runtime || current.runId !== request.runId || current.callId !== request.callId
            || current.tool !== request.tool || current.version !== request.version || current.digest !== request.digest) {
            throw new Error("原画布操作已变化，不可撤销");
        }
    }
    const decision = purpose === "resume" ? "approved" : purpose === "observe" ? "observe" : "undo";
    const card = model.card;
    return decideAgentAction({
        projectId: scope.projectId,
        conversationId: scope.conversationId,
        approvalId: card.approval.approvalId,
        version: card.intent.version,
        digest: card.intent.digest,
        idempotencyKey: `${card.approval.approvalId}:${decision}`,
        decision,
        reason: purpose === "resume" ? card.approval.reason || "" : "",
    });
}

/** 重新报价同样是当前阶段命令：只允许当前 pending 的媒体意图，且绝不自动批准。 */
export async function requoteCanvasApproval(input: {
    scope: CanvasApprovalScope;
    requote: CanvasAgentRequoteInput;
    readFacts: () => CanvasApprovalFacts;
}): Promise<ActionCard> {
    const facts = input.readFacts();
    const { scope, requote } = input;
    if (!scope.account || facts.account !== scope.account) throw new Error("账号已切换，请重新确认");
    if (facts.projectId !== scope.projectId || facts.conversationId !== scope.conversationId) throw new Error("会话范围已切换，请重新确认");
    const resolution = resolveCanvasInteraction({
        scope,
        work: facts.work,
        actions: facts.actions,
        run: facts.run,
    });
    const pending = resolution.pending;
    if (!pending || !pending.identity) throw new Error(resolution.blockedReason || "当前审批已变化，无法重新报价");
    if (pending.identity.approvalId !== requote.approvalId || pending.identity.version !== requote.version || pending.identity.digest !== requote.digest) {
        throw new Error("报价版本已变化，请使用最新报价");
    }
    if (pending.card.intent.stage !== "media") throw new Error("当前操作不支持重新报价");
    return requoteAgentAction({
        ...requote,
        projectId: scope.projectId,
        conversationId: scope.conversationId,
    });
}
