import type { ThreadMessageLike, ThreadSuggestion } from "@assistant-ui/react";
import { normalizeAgentSuggestions } from "@/features/canvas/lib/canvas-agent-suggestions";
import { canvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import { projectActivity } from "./canvas-activity";
import type { CanvasAgentToolEvent, CanvasAssistantMessage, CanvasAssistantReference } from "@/shared/types/canvas";

type CanvasAssistantToolArtifact = {
    runId?: string;
    event: CanvasAgentToolEvent;
    attempts: CanvasAgentToolEvent[];
    folded: boolean;
};

type CanvasUserMetaData = {
    references?: CanvasAssistantReference[];
};

export type CanvasRunStatusData = {
    status?: CanvasAssistantMessage["status"];
    activity?: string;
    pendingToolLabel?: string;
};

type ThreadContentPart = Exclude<ThreadMessageLike["content"], string>[number];
type ThreadToolCallPart = Extract<ThreadContentPart, { type: "tool-call" }>;
type ThreadActivityPart = Extract<ThreadContentPart, { type: "reasoning" | "tool-call" }>;

/** 当前首次审批在 Runtime 中的唯一 Part 绑定；授权身份仍以纯规则与业务命令为准。 */
export type CanvasApprovalPartBinding = {
    runId: string;
    callId: string;
    approvalId: string;
    prompt: string;
    /** 仅来自已校验 Run 快照投影的恢复工具事实；用于刷新后工具缺失时的稳定只读宿主。 */
    recoveredTool?: CanvasAgentToolEvent;
};

export function isCanvasAssistantToolArtifact(value: unknown): value is CanvasAssistantToolArtifact {
    if (!value || typeof value !== "object") return false;
    const candidate = value as Partial<CanvasAssistantToolArtifact>;
    return Boolean(candidate.event && typeof candidate.event === "object" && Array.isArray(candidate.attempts));
}

function toolPartFromFolded(event: CanvasAgentToolEvent, attempts: CanvasAgentToolEvent[], folded: boolean, runId?: string): ThreadToolCallPart {
    const primary = attempts.at(-1) || event;
    const terminal = primary.status === "completed" || primary.status === "failed" || primary.status === "deferred";
    return {
        type: "tool-call",
        toolCallId: primary.id,
        toolName: primary.name,
        args: (primary.arguments || {}) as Record<string, never>,
        artifact: { event: primary, attempts, folded, runId } satisfies CanvasAssistantToolArtifact,
        ...(terminal ? { result: { event: primary, attempts } } : {}),
        ...(primary.status === "failed" ? { isError: true } : {}),
    };
}

function approvedToolPart(event: CanvasAgentToolEvent, binding: CanvasApprovalPartBinding): ThreadToolCallPart {
    const part = toolPartFromFolded(event, [event], false, binding.runId);
    return {
        ...part,
        approval: {
            id: binding.approvalId,
            display: "decision",
            prompt: binding.prompt,
        },
    };
}

function activityPartsFromMessage(message: CanvasAssistantMessage, approval: CanvasApprovalPartBinding | null): ThreadActivityPart[] {
    const parts = projectActivity(message).map((part): ThreadActivityPart => {
        if (part.kind === "reasoning") return { type: "reasoning", text: part.text, status: { type: part.streaming ? "running" : "complete" } };
        return approval && approval.callId === part.primary.id
            ? approvedToolPart(part.primary, approval)
            : toolPartFromFolded(part.primary, part.attempts, part.folded, message.runId);
    });
    // 只有已核对的待审批事实可在尚无连续位置时提供独立可寻址 Part，不写入时间线。
    if (approval && !parts.some((part) => part.type === "tool-call" && part.toolCallId === approval.callId)) {
        const tool = message.toolEvents?.find((item) => item.id === approval.callId);
        if (tool) parts.push(approvedToolPart(tool, approval));
    }
    return parts;
}

function assistantContent(message: CanvasAssistantMessage, approval: CanvasApprovalPartBinding | null): Exclude<ThreadMessageLike["content"], string> {
    const content: Exclude<ThreadMessageLike["content"], string>[number][] = [];
    const status = message.status || "success";
    const activityParts = activityPartsFromMessage(message, approval);
    const displayText = message.text?.trim()
        ? message.text
        : (status === "error" && message.error?.trim() ? message.error : "");
    const hasText = Boolean(displayText.trim());
    const pendingTool = message.toolEvents?.findLast((event) => event.status === "running" || event.status === "pending");
    const pendingToolLabel = pendingTool ? canvasAgentToolPresentation(pendingTool.name).runningLabel : undefined;
    // 已有活动时间线或正文时由 RunActivity 统一呈现状态；仅首字节等待期显示独立运行指示器，避免双重状态条打架。
    const showStatus = status !== "waiting" && activityParts.length === 0 && !hasText && (status === "thinking" || status === "running" || Boolean(message.activity));
    if (showStatus) {
        content.push({
            type: "data-canvas-run-status",
            id: `${message.id}-run-status`,
            data: { status, activity: message.activity, pendingToolLabel } satisfies CanvasRunStatusData,
        });
    }
    content.push(...activityParts);
    if (hasText) {
        content.push({ type: "text", text: displayText });
    }
    if (message.memoryUpdates?.length) {
        content.push({ type: "data-canvas-memory-updates", id: `${message.id}-memory-updates`, data: { updates: message.memoryUpdates } });
    }
    if (message.protocolIssues?.length) {
        content.push({ type: "data-canvas-protocol-issues", id: `${message.id}-protocol-issues`, data: { issues: message.protocolIssues } });
    }
    return content;
}

function userContent(message: CanvasAssistantMessage): Exclude<ThreadMessageLike["content"], string> {
    const content: Exclude<ThreadMessageLike["content"], string>[number][] = [{ type: "text", text: message.text }];
    if (message.references?.length) {
        content.push({
            type: "data-canvas-user-meta",
            id: `${message.id}-user-meta`,
            data: {
                references: message.references,
            } satisfies CanvasUserMetaData,
        });
    }
    return content;
}

function isMediaWaiting(message: CanvasAssistantMessage): boolean {
    const kind = message.waitingCall?.kind;
    if (kind === "media" || kind === "media_batch") return true;
    if (kind === "approval" || kind === "form") return false;
    const pendingTool = message.toolEvents?.findLast((event) => event.status === "pending");
    return pendingTool?.pendingCode === "waiting_media";
}

function messageStatus(message: CanvasAssistantMessage): ThreadMessageLike["status"] {
    if (message.status === "thinking" || message.status === "running") return { type: "running" };
    // waiting_media / waiting_media_batch 属于后台媒体执行等待，非用户人工交互，映射为 running 避免误标「需要你的处理」。
    if (message.status === "waiting") {
        return isMediaWaiting(message) ? { type: "running" } : { type: "requires-action", reason: "tool-calls" };
    }
    if (message.status === "error") return { type: "incomplete", reason: "error" };
    return { type: "complete", reason: "stop" };
}

/** 按 Run 与调用身份整理投影：本地宿主缺失工具时合并真实恢复工具，完全没有本地宿主时才合成只读工具摘要。 */
function prepareApprovalHost(messages: CanvasAssistantMessage[], approval: CanvasApprovalPartBinding | null): { messages: CanvasAssistantMessage[]; hostMessageId?: string; binding: CanvasApprovalPartBinding | null } {
    if (!approval) return { messages, hostMessageId: undefined, binding: null };
    const hosts = messages.filter((message) => message.role === "assistant" && message.runId === approval.runId);
    const exact = hosts.filter((message) => message.toolEvents?.some((event) => event.id === approval.callId));
    const candidates = exact.length ? exact : hosts;
    if (candidates.length > 1) return { messages, binding: null };
    const host = candidates[0];
    const local = host?.toolEvents?.filter((event) => event.id === approval.callId) ?? [];
    const tool = approval.recoveredTool ?? local[0];
    if (local.length > 1 || !tool || tool.id !== approval.callId || tool.status !== "pending" || tool.pendingCode !== "waiting_approval" || tool.approvalId !== approval.approvalId) return { messages, binding: null };
    if (host) {
        const merged = messages.map((message) => message === host
            ? { ...message, toolEvents: [...(message.toolEvents || []).filter((item) => item.id !== approval.callId), tool] }
            : message);
        return { messages: merged, hostMessageId: host.id, binding: approval };
    }
    if (!approval.recoveredTool) return { messages, hostMessageId: undefined, binding: null };
    const synthetic: CanvasAssistantMessage = {
        id: `canvas-recovery-${approval.runId}`,
        role: "assistant",
        text: "",
        status: "waiting",
        runId: approval.runId,
        toolEvents: [approval.recoveredTool],
    };
    return { messages: [...messages, synthetic], hostMessageId: synthetic.id, binding: approval };
}

/** 无审批绑定的历史消息转换结果缓存：流式仅变更末条消息时，前序历史消息 100% 复用旧引用，避免全线程重投影与重渲染。 */
const plainThreadMessageCache = new WeakMap<CanvasAssistantMessage, ThreadMessageLike>();

function convertSingleMessage(message: CanvasAssistantMessage, binding: CanvasApprovalPartBinding | null): ThreadMessageLike {
    if (!binding) {
        const cached = plainThreadMessageCache.get(message);
        if (cached) return cached;
    }
    const converted: ThreadMessageLike = message.role === "user"
        ? { id: message.id, role: "user", content: userContent(message) }
        : {
            id: message.id,
            role: "assistant",
            status: messageStatus(message),
            content: assistantContent(message, binding),
        };
    if (!binding) {
        plainThreadMessageCache.set(message, converted);
    }
    return converted;
}

/** API 会话消息转为 assistant-ui 外部存储消息；运行数据仅保留真实状态与过程，不再挂载审批卡 data part。 */
export function toAssistantThreadMessages(messages: CanvasAssistantMessage[], options: { approval?: CanvasApprovalPartBinding | null } = {}): ThreadMessageLike[] {
    const prepared = prepareApprovalHost(messages, options.approval || null);
    return prepared.messages.map((message) =>
        convertSingleMessage(message, prepared.hostMessageId === message.id ? prepared.binding : null),
    );
}

/** 只有空会话使用创作引导；已有对话绝不向前寻找旧建议。 */
export function buildCanvasAgentSuggestions(messages: CanvasAssistantMessage[], hasSelection: boolean, blocked: boolean): ThreadSuggestion[] {
    if (blocked) return [];
    if (messages.length) {
        const last = messages.at(-1);
        if (last?.role !== "assistant" || last.status !== "success" || !last.text?.trim()) return [];
        return (normalizeAgentSuggestions(last.suggestions) ?? []).map((prompt) => ({ title: prompt, prompt }));
    }
    const prompts = ["整理当前画布", "拆分视频分镜", "检查待办与任务"];
    if (hasSelection) prompts.unshift("围绕选中素材继续创作");
    return prompts.map((prompt) => ({ title: prompt, prompt }));
}
