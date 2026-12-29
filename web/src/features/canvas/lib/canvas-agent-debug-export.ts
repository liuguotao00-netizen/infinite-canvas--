import type {
    CanvasAgentConfig,
    CanvasAssistantMessage,
    CanvasAssistantSession,
    CanvasNodeData,
} from "@/shared/types/canvas";

const SENSITIVE_KEY_PATTERN = /(api[_-]?key|access[_-]?token|refresh[_-]?token|secret|password|passwd|authorization|cookie|set-cookie|token|credential|signature|private[_-]?key|session[_-]?token|x-api-key)/i;
const DATA_URL_PATTERN = /data:[a-z0-9.+-]+\/[a-z0-9.+-]+(?:;[^,\s"']+)*,[^\s"']+/gi;
const BEARER_PATTERN = /\bBearer\s+[A-Za-z0-9._~+/=-]{6,}/gi;
const API_KEY_PATTERN = /\b(?:sk-[A-Za-z0-9_-]{12,}|AIza[0-9A-Za-z_-]{20,}|gh[pousr]_[A-Za-z0-9]{20,})\b/g;
const JWT_PATTERN = /\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b/g;
const HTTP_URL_PATTERN = /https?:\/\/[^\s"'<>)}\]]+/gi;
const MAX_STRING_LENGTH = 8000;
const MAX_RECURSION_DEPTH = 12;

type AgentDebugExportInput = {
    canvasId: string;
    isDraftProject?: boolean;
    mode: "api" | "codex";
    isRunning: boolean;
    cameraFollowEnabled: boolean;
    agentConfig: CanvasAgentConfig;
    activeSession: CanvasAssistantSession | null;
    displayedMessages: readonly CanvasAssistantMessage[];
    sessions: readonly CanvasAssistantSession[];
    nodes: readonly CanvasNodeData[];
    selectedNodeIds: ReadonlySet<string>;
    codexSummary?: {
        status?: string;
        model?: string;
        effort?: string;
        pendingConfirmations?: number;
    };
};

function sanitizeHttpUrl(rawUrl: string): string {
    try {
        const parsed = new URL(rawUrl);
        const hasCredentials = Boolean(parsed.username || parsed.password);
        const hasQuery = Boolean(parsed.search);
        const hasHash = Boolean(parsed.hash);
        const cleanBase = `${parsed.protocol}//${parsed.host}${parsed.pathname}`;
        const suffix = [
            hasCredentials ? "[redacted-auth]" : "",
            hasQuery ? "?[redacted]" : "",
            hasHash ? "#[redacted]" : "",
        ].filter(Boolean).join("");
        return suffix ? `${cleanBase}${suffix}` : cleanBase;
    } catch {
        return rawUrl;
    }
}

function redactString(value: string, depth: number): string {
    const trimmed = value.trim();
    if (
        depth < MAX_RECURSION_DEPTH - 2
        && trimmed.length >= 2
        && trimmed.length <= 64_000
        && ((trimmed.startsWith("{") && trimmed.endsWith("}")) || (trimmed.startsWith("[") && trimmed.endsWith("]")))
    ) {
        try {
            const parsed = JSON.parse(trimmed) as unknown;
            const redacted = redactValue(parsed, depth + 1, new WeakSet<object>());
            return truncateString(JSON.stringify(redacted));
        } catch {
            // 非合法 JSON 串，继续走常规字符串脱敏。
        }
    }

    const sanitized = value
        .replace(DATA_URL_PATTERN, "[redacted-data-url]")
        .replace(BEARER_PATTERN, "Bearer [redacted]")
        .replace(JWT_PATTERN, "[redacted-jwt]")
        .replace(API_KEY_PATTERN, "[redacted-key]")
        .replace(HTTP_URL_PATTERN, (match) => sanitizeHttpUrl(match));

    return truncateString(sanitized);
}

function truncateString(value: string): string {
    if (value.length <= MAX_STRING_LENGTH) return value;
    const omitted = value.length - MAX_STRING_LENGTH;
    return `${value.slice(0, MAX_STRING_LENGTH)}…[truncated ${omitted} chars]`;
}

function redactValue(value: unknown, depth: number, seen: WeakSet<object>): unknown {
    if (value === null || value === undefined) return value;
    if (typeof value === "string") return redactString(value, depth);
    if (typeof value === "number" || typeof value === "boolean") return value;
    if (typeof value === "bigint") return value.toString();
    if (typeof value !== "object") return `[${typeof value}]`;
    if (depth >= MAX_RECURSION_DEPTH) return "[max-depth]";
    if (seen.has(value)) return "[circular]";

    seen.add(value);
    try {
        if (value instanceof Date) return value.toISOString();
        if (value instanceof Error) {
            return {
                name: value.name,
                message: redactString(value.message, depth + 1),
            };
        }
        if (Array.isArray(value)) {
            return value.map((item) => redactValue(item, depth + 1, seen));
        }
        const record = value as Record<string, unknown>;
        const out: Record<string, unknown> = {};
        for (const [key, item] of Object.entries(record)) {
            if (SENSITIVE_KEY_PATTERN.test(key)) {
                out[key] = "[redacted]";
            } else {
                out[key] = redactValue(item, depth + 1, seen);
            }
        }
        return out;
    } finally {
        seen.delete(value);
    }
}

function summarizeMessage(message: CanvasAssistantMessage) {
    return {
        id: message.id,
        role: message.role,
        runId: message.runId,
        diagnosticId: message.diagnosticId,
        status: message.status,
        activity: message.activity,
        text: message.text,
        activityTimeline: message.activityTimeline,
        waitingCall: message.waitingCall,
        protocolIssues: message.protocolIssues,
        references: message.references?.map((ref) => ({
            id: ref.id,
            type: ref.type,
            label: ref.label,
            title: ref.title,
            mimeType: ref.mimeType,
            hasDataUrl: Boolean(ref.dataUrl),
            hasUrl: Boolean(ref.url),
            hasStorageKey: Boolean(ref.storageKey),
        })),
        imageCount: message.images?.length || 0,
        toolEvents: message.toolEvents?.map((event) => ({
            id: event.id,
            groupId: event.groupId,
            name: event.name,
            status: event.status,
            summary: event.summary,
            code: event.code,
            outcome: event.outcome,
            pendingCode: event.pendingCode,
            deferredCode: event.deferredCode,
            errorClass: event.errorClass,
            reason: event.reason,
            field: event.field,
            issue: event.issue,
            diagnosticId: event.diagnosticId,
            nodeId: event.nodeId,
            nodeIds: event.nodeIds,
            taskId: event.taskId,
            approvalId: event.approvalId,
            attempt: event.attempt,
            maxAttempts: event.maxAttempts,
            protocolIssue: event.protocolIssue,
            undoStatus: event.undoStatus,
            arguments: event.arguments,
            receipt: event.receipt,
            delivery: event.delivery,
        })),
    };
}

/**
 * 构造一键可分享的脱敏 Agent 调试诊断快照：
 * - 保留会话消息、工具调用链路、运行状态与画布拓扑摘要，便于复现与定位故障；
 * - 递归清理全部密钥、Bearer/JWT Token、URL 认证/签名查询参数及本地 `data:` 媒体载荷。
 */
export function buildAgentDebugExport(input: AgentDebugExportInput): Record<string, unknown> {
    const nodeTypeCounts: Record<string, number> = {};
    const nodesSummary = input.nodes.map((node) => {
        nodeTypeCounts[node.type] = (nodeTypeCounts[node.type] || 0) + 1;
        return {
            id: node.id,
            type: node.type,
            status: node.metadata?.status || "idle",
            width: node.width,
            height: node.height,
            hasContent: Boolean(node.metadata?.content || node.metadata?.storageKey),
            groupId: node.metadata?.groupId,
            batchRootId: node.metadata?.batchRootId,
        };
    });

    const rawSnapshot = {
        schemaVersion: 1,
        exportedAt: new Date().toISOString(),
        runtime: {
            mode: input.mode,
            isRunning: input.isRunning,
            isDraftProject: Boolean(input.isDraftProject),
            cameraFollowEnabled: input.cameraFollowEnabled,
            userAgent: typeof navigator !== "undefined" ? navigator.userAgent : undefined,
        },
        canvas: {
            canvasId: input.canvasId,
            nodeCount: input.nodes.length,
            selectedNodeCount: input.selectedNodeIds.size,
            nodeTypeCounts,
            nodesSummary,
        },
        agentConfig: input.agentConfig,
        activeSession: input.activeSession
            ? {
                id: input.activeSession.id,
                provider: input.activeSession.provider,
                title: input.activeSession.title,
                createdAt: input.activeSession.createdAt,
                updatedAt: input.activeSession.updatedAt,
                thinkingLevel: input.activeSession.provider === "api" ? input.activeSession.thinkingLevel : undefined,
                runId: input.activeSession.provider === "api" ? input.activeSession.runId : undefined,
                lastEventSeq: input.activeSession.provider === "api" ? input.activeSession.lastEventSeq : undefined,
                codexThreadId: input.activeSession.provider === "codex" ? input.activeSession.codexThreadId : undefined,
                contextUsage: input.activeSession.contextUsage,
                messageCount: input.displayedMessages.length,
                messages: input.displayedMessages.map(summarizeMessage),
            }
            : null,
        sessionsSummary: input.sessions.map((session) => ({
            id: session.id,
            provider: session.provider,
            title: session.title,
            messageCount: session.messages.length,
            updatedAt: session.updatedAt,
        })),
        ...(input.codexSummary ? { codex: input.codexSummary } : {}),
    };

    return redactValue(rawSnapshot, 0, new WeakSet<object>()) as Record<string, unknown>;
}

/** 将脱敏诊断对象序列化为 JSON 文件并触发浏览器下载，同时及时释放 ObjectURL。 */
export function downloadAgentDebugExport(payload: Record<string, unknown>, canvasId: string): string {
    const safeCanvas = (canvasId || "canvas").replace(/[^a-zA-Z0-9_-]/g, "").slice(0, 24) || "canvas";
    const stamp = new Date().toISOString().replace(/[:.]/g, "-");
    const filename = `agent-diagnostics-${safeCanvas}-${stamp}.json`;
    const blob = new Blob([`${JSON.stringify(payload, null, 2)}\n`], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    try {
        const link = document.createElement("a");
        link.href = url;
        link.download = filename;
        link.rel = "noopener";
        document.body.appendChild(link);
        link.click();
        link.remove();
    } finally {
        URL.revokeObjectURL(url);
    }
    return filename;
}
