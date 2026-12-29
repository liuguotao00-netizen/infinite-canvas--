import type {
    CanvasAgentRetryContext,
    CanvasAgentRetryMediaSelection,
    CanvasAgentState,
    CanvasAssistantMessage,
    CanvasAssistantSession,
    CanvasProject,
} from "@/shared/types/canvas";

/** 最小媒体选择字段白名单：重试只保存这些非敏感配置，不复制 Base64、凭据或授权。 */
const MEDIA_STRING_KEYS = ["logicalModelId", "channelId", "modelKey", "size", "quality", "vquality", "voice", "instructions", "audioFormat", "audioSpeed"] as const;

export function cloneRetryMediaSelection(raw: unknown): CanvasAgentRetryMediaSelection {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
    const source = raw as Record<string, unknown>;
    const result: CanvasAgentRetryMediaSelection = {};
    for (const key of MEDIA_STRING_KEYS) {
        if (typeof source[key] === "string") result[key] = source[key] as string;
    }
    if (typeof source.seconds === "number" && Number.isFinite(source.seconds)) result.seconds = source.seconds;
    if (typeof source.generateAudio === "boolean") result.generateAudio = source.generateAudio;
    return result;
}

function sanitizePinnedSkillIds(raw: unknown): string[] {
    if (!Array.isArray(raw)) return [];
    const seen = new Set<string>();
    const ids: string[] = [];
    for (const item of raw) {
        if (typeof item !== "string") continue;
        const id = item.trim();
        if (!id || seen.has(id)) continue;
        seen.add(id);
        ids.push(id);
    }
    return ids;
}

/** 校验并重整持久化/远端返回的重试快照，丢弃未知字段与损坏条目。 */
export function sanitizeCanvasAgentRetryContext(raw: unknown): CanvasAgentRetryContext | null {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
    const source = raw as Record<string, unknown>;
    if (typeof source.prompt !== "string" || typeof source.textModel !== "string" || typeof source.textChannelId !== "string") return null;
    const references = Array.isArray(source.references)
        ? source.references.flatMap((item) => {
            if (!item || typeof item !== "object" || Array.isArray(item)) return [];
            const reference = item as Record<string, unknown>;
            if (typeof reference.id !== "string" || !reference.id || typeof reference.type !== "string" || !reference.type) return [];
            return [{
                id: reference.id,
                type: reference.type,
                ...(typeof reference.title === "string" ? { title: reference.title } : {}),
                ...(typeof reference.label === "string" ? { label: reference.label } : {}),
            }];
        })
        : [];
    const pinnedSkillIds = sanitizePinnedSkillIds(source.pinnedSkillIds);
    const media = source.media && typeof source.media === "object" && !Array.isArray(source.media) ? source.media as Record<string, unknown> : {};
    const optionalString = (key: string) => (typeof source[key] === "string" && (source[key] as string).length ? { [key]: source[key] as string } : {});
    const optionalNumber = (key: string) => (typeof source[key] === "number" && Number.isFinite(source[key] as number) ? { [key]: source[key] as number } : {});
    return {
        prompt: source.prompt,
        references,
        selectedNodeIds: Array.isArray(source.selectedNodeIds) ? source.selectedNodeIds.filter((item): item is string => typeof item === "string") : [],
        pinnedSkillIds,
        textModel: source.textModel,
        textChannelId: source.textChannelId,
        ...optionalString("textThinkingLevel"),
        ...optionalString("logicalModelId"),
        ...optionalString("channelId"),
        ...optionalString("modelKey"),
        media: {
            image: cloneRetryMediaSelection(media.image),
            video: cloneRetryMediaSelection(media.video),
            audio: cloneRetryMediaSelection(media.audio),
        },
        ...optionalNumber("maxCredits"),
        ...optionalNumber("maxSteps"),
        ...optionalNumber("maxGenerationTasks"),
        ...optionalNumber("maxVideoSeconds"),
        ...(typeof source.enableVideoAnalysis === "boolean" ? { enableVideoAnalysis: source.enableVideoAnalysis } : {}),
    };
}

/** 按助手消息 ID 白名单收敛重试快照，丢弃孤立或损坏条目。 */
export function normalizeRetryContexts(
    raw: unknown,
    messages: CanvasAssistantMessage[],
): Record<string, CanvasAgentRetryContext> | undefined {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return undefined;
    const assistantIds = new Set(messages.filter((message) => message.role === "assistant").map((message) => message.id));
    const result: Record<string, CanvasAgentRetryContext> = {};
    for (const [messageId, value] of Object.entries(raw)) {
        if (!assistantIds.has(messageId)) continue;
        const context = sanitizeCanvasAgentRetryContext(value);
        if (context) result[messageId] = context;
    }
    return Object.keys(result).length ? result : undefined;
}

function defaultAgentState(): CanvasAgentState {
    return {
        phase: "intake",
        approvedNodeIds: [],
        referenceNodeIds: [],
        pendingTaskIds: [],
        completedTaskIds: [],
    };
}

/** 临时流式思考段 ID 前缀：落盘投影必须剔除，杜绝半截非持久化思考污染本地/云端存储。 */
const EPHEMERAL_REASONING_PREFIX = "ephemeral-reasoning-";

/**
 * 持久化落盘/云同步唯一权威投影：
 * - 严禁在 React 内存更新（`commitSessions`）中调用，避免截断 `agent_delta` 实时打字机文本；
 * - 仅在本地 IndexedDB 落盘与云端同步出口调用，强制将非错误态 API 助手消息 `text` 收敛为 `committedText ?? ""`，
 *   物理隔离非持久化流式缓冲，确保刷新恢复后收到 `message_end` 零双拼；
 * - 豁免 `status === "error"` 消息并保留其错误文案，确保失败气泡刷新不空白；
 * - 过滤掉 `activityTimeline` 中以 `ephemeral-reasoning-` 开头的临时思考段。
 */
export function projectSessionForStorage(session: CanvasAssistantSession): CanvasAssistantSession {
    if (session.provider === "codex") {
        const pinnedSkillIds = sanitizePinnedSkillIds(session.pinnedSkillIds);
        return {
            id: session.id,
            provider: "codex",
            title: session.title,
            messages: session.messages,
            ...(pinnedSkillIds.length ? { pinnedSkillIds } : {}),
            ...(session.contextUsage ? { contextUsage: session.contextUsage } : {}),
            ...(session.codexThreadId ? { codexThreadId: session.codexThreadId } : {}),
            ...(session.codexServiceId ? { codexServiceId: session.codexServiceId } : {}),
            ...(session.codexModel ? { codexModel: session.codexModel } : {}),
            ...(session.codexEffort ? { codexEffort: session.codexEffort } : {}),
            agentState: session.agentState || defaultAgentState(),
            createdAt: session.createdAt,
            updatedAt: session.updatedAt,
        };
    }
    const retryContexts = session.retryContexts ? normalizeRetryContexts(session.retryContexts, session.messages) : undefined;
    let messagesChanged = false;
    const persistedMessages = session.messages.map((message) => {
        if (message.role !== "assistant") return message;
        let nextMessage = message;
        if (message.activityTimeline?.some((segment) => segment.kind === "reasoning" && segment.id.startsWith(EPHEMERAL_REASONING_PREFIX))) {
            nextMessage = {
                ...nextMessage,
                activityTimeline: message.activityTimeline.filter(
                    (segment) => !(segment.kind === "reasoning" && segment.id.startsWith(EPHEMERAL_REASONING_PREFIX)),
                ),
            };
        }
        // 失败态消息豁免 committedText 覆盖，保留错误文本与显式 error 字段，避免刷新后气泡空白。
        if (message.status !== "error" && message.committedText !== undefined) {
            const committed = message.committedText ?? "";
            if (nextMessage.text !== committed) {
                nextMessage = { ...nextMessage, text: committed };
            }
        } else if (message.status === "error" && !nextMessage.error && nextMessage.text.trim()) {
            nextMessage = { ...nextMessage, error: nextMessage.text };
        }
        if (nextMessage !== message) messagesChanged = true;
        return nextMessage;
    });
    const pinnedSkillIds = sanitizePinnedSkillIds(session.pinnedSkillIds);
    return {
        id: session.id,
        provider: "api",
        uiSchema: 3,
        title: session.title,
        messages: messagesChanged ? persistedMessages : session.messages,
        ...(pinnedSkillIds.length ? { pinnedSkillIds } : {}),
        ...(session.contextUsage ? { contextUsage: session.contextUsage } : {}),
        ...(session.runId ? { runId: session.runId } : {}),
        lastEventSeq: session.lastEventSeq || 0,
        ...(session.thinkingLevel ? { thinkingLevel: session.thinkingLevel } : {}),
        ...(retryContexts ? { retryContexts } : {}),
        createdAt: session.createdAt,
        updatedAt: session.updatedAt,
    };
}

/** 批量投影会话列表供本地落盘或云端同步；空数组直接原样返回避免无谓分配。 */
export function projectChatSessionsForStorage(
    sessions: CanvasAssistantSession[] | undefined,
): CanvasAssistantSession[] {
    if (!sessions || sessions.length === 0) return sessions || [];
    return sessions.map(projectSessionForStorage);
}

/** 投影单个画布项目用于持久化落盘：仅当存在会话时投影 chatSessions，不修改内存对象。 */
export function projectCanvasProjectForStorage(project: CanvasProject): CanvasProject {
    if (!project.chatSessions?.length) return project;
    return {
        ...project,
        chatSessions: project.chatSessions.map(projectSessionForStorage),
    };
}
