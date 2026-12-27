import type { AssistantRuntime, RespondToToolApprovalOptions } from "@assistant-ui/react";
import type { CanvasApprovalStageIdentity } from "./canvas-approval-policy";

/**
 * API 对话的 ToolApproval 适配器：只通过公开 Runtime API 寻址工具 Part 并调用 respondToToolApproval，
 * 再在 onRespondToToolApproval 回调中核对本次点击的在途记录。它不是审批状态存储，也不直接调用 HTTP。
 */

export type CreatedCanvasApprovalAdapter = {
    requestDecision: (input: { identity: CanvasApprovalStageIdentity; decision: "approved" | "rejected"; reason?: string }) => Promise<void>;
    handleToolApprovalResponse: (options: RespondToToolApprovalOptions) => Promise<void>;
    reset: () => void;
};

type PendingClick = {
    identity: CanvasApprovalStageIdentity;
    decision: "approved" | "rejected";
    reason: string;
    consumed: boolean;
};

type HostMessage = {
    id: string;
    content: readonly { type: string; toolCallId?: string; approval?: { id: string } }[];
};

/** 按调用 ID 与审批 ID 在公开 Runtime 消息中唯一寻找宿主消息；不依赖组件挂载或本地注册表。 */
function locateHostMessage(runtime: AssistantRuntime, identity: CanvasApprovalStageIdentity): HostMessage {
    const messages = runtime.thread.getState().messages as unknown as HostMessage[];
    const hosts = messages.filter((message) => message.content.some((part) => (
        part.type === "tool-call" && part.toolCallId === identity.callId && part.approval?.id === identity.approvalId
    )));
    if (hosts.length !== 1) throw new Error(hosts.length > 1 ? "检测到多个工具宿主，无法确认审批" : "未找到当前审批对应的工具调用，请重新同步");
    const host = hosts[0]!;
    const parts = host.content.filter((part) => part.type === "tool-call" && part.toolCallId === identity.callId);
    if (parts.length !== 1) throw new Error("工具调用标识不唯一，无法确认审批");
    return host;
}

export function createCanvasApprovalAdapter(options: {
    getRuntime: () => AssistantRuntime | null;
    getCurrentPending: (identity: CanvasApprovalStageIdentity, decision: "approved" | "rejected") => { allowed: boolean; reason?: string };
    submit: (identity: CanvasApprovalStageIdentity, decision: "approved" | "rejected", reason: string) => Promise<unknown>;
}): CreatedCanvasApprovalAdapter {
    let pending: PendingClick | null = null;

    return {
        async requestDecision({ identity, decision, reason }) {
            if (pending) throw new Error("已有审批决定正在提交，请稍候");
            const current = options.getCurrentPending(identity, decision);
            if (!current.allowed) throw new Error(current.reason || "审批阶段已变化，请重新同步后确认");
            const runtime = options.getRuntime();
            if (!runtime) throw new Error("对话运行时尚未就绪");
            const host = locateHostMessage(runtime, identity);
            const partRuntime = runtime.thread.getMessageById(host.id).getMessagePartByToolCallId(identity.callId);
            const part = partRuntime.getState();
            if (part.type !== "tool-call") throw new Error("工具调用部件类型无效，无法确认审批");
            if (part.toolCallId !== identity.callId || part.approval?.id !== identity.approvalId) throw new Error("工具审批协议标识不一致，请重新同步");
            if (part.approval.approved !== undefined || part.approval.resolution !== undefined) throw new Error("审批已处理或失效，请重新同步");
            if (part.approval.display !== undefined && part.approval.display !== "decision") throw new Error("当前审批呈现协议不匹配，无法确认");
            const click: PendingClick = { identity, decision, reason: reason ?? "", consumed: false };
            pending = click;
            try {
                await partRuntime.respondToToolApproval({ approved: decision === "approved", ...(click.reason ? { reason: click.reason } : {}) });
                if (!click.consumed) throw new Error("审批协议未完成提交，请重新同步");
            } finally {
                if (pending === click) pending = null;
            }
        },

        async handleToolApprovalResponse(raw) {
            const click = pending;
            if (!click || click.consumed) throw new Error("没有与本次点击匹配的审批请求");
            if (raw.optionId !== undefined || raw.text !== undefined || "answers" in raw) throw new Error("审批只接受明确的批准或拒绝决定");
            if (raw.approvalId !== click.identity.approvalId) throw new Error("审批回调与当前点击不一致");
            if (typeof raw.approved !== "boolean" || raw.approved !== (click.decision === "approved")) throw new Error("审批决定与当前点击不一致");
            if ((raw.reason ?? "") !== click.reason) throw new Error("审批理由与当前点击不一致");
            // 先消费本次在途记录，重复回调或下方提交失败后的迟到回调都必须零请求拒绝。
            click.consumed = true;
            await options.submit(click.identity, click.decision, click.reason);
        },

        reset() {
            pending = null;
        },
    };
}
