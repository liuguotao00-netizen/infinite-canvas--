import { nanoid } from "nanoid";

import { normalizeAgentSuggestions } from "@/features/canvas/lib/canvas-agent-suggestions";
import { validateStoredContextUsage } from "@/features/canvas/lib/context-usage";
import type {
    ApiCanvasAssistantSession,
    CanvasAgentContextUsage,
    CanvasAgentRetryContext,
    CanvasAgentState,
    CanvasAssistantMessage,
    CanvasAssistantSession,
    CodexCanvasAssistantSession,
} from "@/shared/types/canvas";
import {
    sessionCleanupLedger,
    type SessionCleanupLedger,
    type SessionCleanupLedgerEntry,
    type SessionCleanupLedgerStage,
    type SessionCleanupProvider,
} from "./canvas-agent-session-cleanup-ledger";
import { sanitizeCanvasAgentRetryContext } from "./canvas-agent-run-request";

function normalizeRetryContexts(raw: unknown, messages: CanvasAssistantMessage[]): Record<string, CanvasAgentRetryContext> | undefined {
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

function normalizeAgentState(raw: unknown): CanvasAgentState {
    if (!raw || typeof raw !== "object") return defaultAgentState();
    const source = raw as Partial<CanvasAgentState>;
    return {
        phase: source.phase || "intake",
        brief: source.brief,
        targetDurationSeconds: source.targetDurationSeconds,
        approvedPlan: source.approvedPlan,
        approvedNodeIds: Array.isArray(source.approvedNodeIds) ? source.approvedNodeIds.filter((id): id is string => typeof id === "string") : [],
        referenceNodeIds: Array.isArray(source.referenceNodeIds) ? source.referenceNodeIds.filter((id): id is string => typeof id === "string") : [],
        pendingTaskIds: Array.isArray(source.pendingTaskIds) ? source.pendingTaskIds.filter((id): id is string => typeof id === "string") : [],
        completedTaskIds: Array.isArray(source.completedTaskIds) ? source.completedTaskIds.filter((id): id is string => typeof id === "string") : [],
    };
}

export function isApiCanvasAgentSession(session: CanvasAssistantSession | null | undefined): session is ApiCanvasAssistantSession {
    return Boolean(session) && (session as CanvasAssistantSession).provider !== "codex";
}

export function isCodexCanvasAgentSession(session: CanvasAssistantSession | null | undefined): session is CodexCanvasAssistantSession {
    return Boolean(session) && (session as CanvasAssistantSession).provider === "codex";
}

function validateCodexContextUsage(raw: unknown): CanvasAgentContextUsage | undefined {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return undefined;
    const source = raw as Record<string, unknown>;
    if (!Object.keys(source).every((key) => ["tokens", "contextWindow", "threadId"].includes(key))) return undefined;
    if (typeof source.tokens !== "number" || !Number.isSafeInteger(source.tokens) || source.tokens < 0) return undefined;
    if (source.contextWindow !== undefined && source.contextWindow !== null && (typeof source.contextWindow !== "number" || !Number.isSafeInteger(source.contextWindow) || source.contextWindow <= 0)) return undefined;
    if (source.threadId !== undefined && typeof source.threadId !== "string") return undefined;
    return {
        tokens: source.tokens,
        ...(source.contextWindow !== undefined ? { contextWindow: source.contextWindow as number | null } : {}),
        ...(source.threadId !== undefined ? { threadId: source.threadId as string } : {}),
    };
}

/** 每次新建或删除重置会话均生成全新 UUID，禁止复用已删除的 conversationId。 */
function createConversationId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
    return nanoid();
}

export function createApiCanvasAgentSession(id = createConversationId()): ApiCanvasAssistantSession {
    const now = new Date().toISOString();
    return { id, provider: "api", uiSchema: 2, title: "新对话", messages: [], lastEventSeq: 0, createdAt: now, updatedAt: now };
}

export function createCodexCanvasAgentSession(id = createConversationId()): CodexCanvasAssistantSession {
    const now = new Date().toISOString();
    return { id, provider: "codex", title: "新对话", messages: [], agentState: defaultAgentState(), createdAt: now, updatedAt: now };
}

/** 会话投影规范化：API 会话硬切丢弃旧协议状态字段；Codex 会话只保留其专属字段。 */
export function normalizeAssistantSessions(raw: unknown[]): CanvasAssistantSession[] {
    const result: CanvasAssistantSession[] = [];
    raw.forEach((item) => {
        if (!item || typeof item !== "object") return;
        const source = item as Record<string, unknown>;
        // 不对旧浏览器循环的协议状态构造新的可续聊身份。
        if ((source.provider !== "api" && source.provider !== "codex") || typeof source.id !== "string" || !source.id.trim() || !Array.isArray(source.messages)) return;
        if (source.provider === "api" && source.uiSchema !== 2) return;
        if ("protocolMessages" in source || "contextCheckpoint" in source || "jsonToolFallbackMode" in source || (source.provider === "api" && ("agentState" in source || "codexThreadId" in source))) return;
        const id = source.id;
        const title = typeof source.title === "string" && source.title ? source.title : "新对话";
        const messages = (source.messages as CanvasAssistantMessage[]).map((message) => {
            if (message?.suggestions === undefined) return message;
            const suggestions = message.role === "assistant" && message.status === "success"
                ? normalizeAgentSuggestions(message.suggestions) : undefined;
            return { ...message, suggestions };
        });
        const activeSkills = Array.isArray(source.activeSkills) ? source.activeSkills as CanvasAssistantSession["activeSkills"] : undefined;
        const createdAt = typeof source.createdAt === "string" ? source.createdAt : new Date().toISOString();
        const updatedAt = typeof source.updatedAt === "string" ? source.updatedAt : createdAt;
        const base = { id, title, messages, ...(activeSkills ? { activeSkills } : {}), createdAt, updatedAt };
        if (source.provider === "codex") {
            const contextUsage = validateCodexContextUsage(source.contextUsage);
            const session: CodexCanvasAssistantSession = {
                ...base,
                provider: "codex",
                ...(contextUsage ? { contextUsage } : {}),
                ...(typeof source.codexThreadId === "string" && source.codexThreadId ? { codexThreadId: source.codexThreadId } : {}),
                ...(typeof source.codexServiceId === "string" && source.codexServiceId ? { codexServiceId: source.codexServiceId } : {}),
                ...(typeof source.codexModel === "string" && source.codexModel ? { codexModel: source.codexModel } : {}),
                ...(typeof source.codexEffort === "string" && source.codexEffort ? { codexEffort: source.codexEffort } : {}),
                agentState: normalizeAgentState(source.agentState),
            };
            result.push(session);
            return;
        }
        // API 用量只接受新版双范围结构；旧 {tokens, contextWindow} 与不合法记录直接丢弃，不影响消息。
        const contextUsage = validateStoredContextUsage(source.contextUsage);
        const retryContexts = normalizeRetryContexts(source.retryContexts, messages as CanvasAssistantMessage[]);
        const session: ApiCanvasAssistantSession = {
            ...base,
            provider: "api",
            uiSchema: 2,
            ...(contextUsage ? { contextUsage } : {}),
            ...(typeof source.runId === "string" && source.runId ? { runId: source.runId } : {}),
            lastEventSeq: typeof source.lastEventSeq === "number" && source.lastEventSeq > 0 ? source.lastEventSeq : 0,
            ...(typeof source.thinkingLevel === "string" && source.thinkingLevel ? { thinkingLevel: source.thinkingLevel } : {}),
            ...(retryContexts ? { retryContexts } : {}),
        };
        result.push(session);
    });
    return result;
}

type CanvasAgentSessionProvider = SessionCleanupProvider;

type RemovedSessionTarget = {
    sessionId: string;
    provider: CanvasAgentSessionProvider;
    title: string;
    codexThread?: { threadId: string; serviceId?: string };
};

type RemovedSessionTargets = {
    sessionIds: string[];
    targets: RemovedSessionTarget[];
};

/** 收集当前模式下被删除会话需要清理的平台会话与 Codex 线程目标；只处理明确传入且存在于当前模式的会话。 */
export function collectRemovedSessionTargets(sessions: CanvasAssistantSession[], ids: string[], mode: CanvasAgentSessionProvider): RemovedSessionTargets {
    const wanted = new Set(ids);
    const targets = sessions
        .filter((session) => (isCodexCanvasAgentSession(session) ? "codex" : "api") === mode && wanted.has(session.id))
        .map((session) => {
            const provider: CanvasAgentSessionProvider = isCodexCanvasAgentSession(session) ? "codex" : "api";
            const codexThread = isCodexCanvasAgentSession(session) && session.codexThreadId
                ? { threadId: session.codexThreadId, ...(session.codexServiceId ? { serviceId: session.codexServiceId } : {}) }
                : undefined;
            return {
                sessionId: session.id,
                provider,
                title: session.title || "新对话",
                ...(codexThread ? { codexThread } : {}),
            };
        });
    return { sessionIds: targets.map((target) => target.sessionId), targets };
}

export type SessionCleanupFailureStage = SessionCleanupLedgerStage;

export type SessionCleanupFailure = {
    sessionId: string;
    provider: CanvasAgentSessionProvider;
    title: string;
    stage: SessionCleanupFailureStage;
    targetId: string;
    message: string;
};

type SessionCleanupEntryResult = {
    sessionId: string;
    provider: CanvasAgentSessionProvider;
    title: string;
    platform: { status: "deleted" | "failed"; sessionId: string; error?: string };
    codex: { status: "archived" | "failed" | "skipped"; threadId?: string; error?: string };
    removed: boolean;
};

type SessionCleanupResult = {
    removedSessionIds: string[];
    failures: SessionCleanupFailure[];
    results: SessionCleanupEntryResult[];
};

function cleanupErrorMessage(error: unknown, fallback: string) {
    return error instanceof Error && error.message.trim() ? error.message.trim() : fallback;
}

function initialLedgerEntry(projectId: string, target: RemovedSessionTarget): SessionCleanupLedgerEntry {
    return {
        projectId,
        sessionId: target.sessionId,
        provider: target.provider,
        title: target.title,
        ...(target.codexThread ? { codexThread: target.codexThread } : {}),
        platformDeleted: false,
        codexArchive: "pending",
        failureStage: null,
        failureMessage: "",
        updatedAt: new Date().toISOString(),
    };
}

function ledgerEntryToTarget(entry: SessionCleanupLedgerEntry): RemovedSessionTarget {
    return {
        sessionId: entry.sessionId,
        provider: entry.provider,
        title: entry.title,
        ...(entry.codexThread ? { codexThread: entry.codexThread } : {}),
    };
}

/**
 * 逐会话清理平台会话与 Codex 线程，分别记录每一步真实结果：
 * 平台会话清理是基础步骤（幂等），成功后若为 Codex 会话且已绑定线程再归档原线程；
 * 传入持久化台账时先落台账再执行，刷新/重启/双窗口重试只补做未完成步骤，完整成功后清除台账；
 * 任一必需步骤失败都保留该会话（removed=false）并返回明确失败阶段，调用方仅移除成功项、保留失败项可重试。
 */
export async function cleanupRemovedSessions(options: {
    targets: RemovedSessionTargets;
    projectId: string;
    archiveCodex: (threadId: string, serviceId?: string) => Promise<void>;
    deleteApiConversation: (projectId: string, conversationId: string) => Promise<void>;
    ledger?: SessionCleanupLedger | null;
}): Promise<SessionCleanupResult> {
    const removedSessionIds: string[] = [];
    const failures: SessionCleanupFailure[] = [];
    const results: SessionCleanupEntryResult[] = [];
    for (const target of options.targets.targets) {
        const ledger = options.ledger || null;
        let entry: SessionCleanupLedgerEntry | null = ledger
            ? await ledger.get(options.projectId, target.sessionId)
            : null;
        const persistEntry = async () => {
            if (!ledger || !entry) return;
            entry.updatedAt = new Date().toISOString();
            await ledger.put(entry);
        };
        if (ledger && !entry) {
            entry = initialLedgerEntry(options.projectId, target);
            await persistEntry();
        }
        let platform: SessionCleanupEntryResult["platform"];
        if (entry?.platformDeleted) {
            platform = { status: "deleted", sessionId: target.sessionId };
        } else {
            try {
                await options.deleteApiConversation(options.projectId, target.sessionId);
                platform = { status: "deleted", sessionId: target.sessionId };
                if (entry) {
                    entry.platformDeleted = true;
                    entry.failureStage = null;
                    entry.failureMessage = "";
                    await persistEntry();
                }
            } catch (error) {
                const message = cleanupErrorMessage(error, "平台会话清理失败");
                platform = { status: "failed", sessionId: target.sessionId, error: message };
                failures.push({ sessionId: target.sessionId, provider: target.provider, title: target.title, stage: "platform_delete", targetId: target.sessionId, message });
                if (entry) {
                    entry.failureStage = "platform_delete";
                    entry.failureMessage = message;
                    await persistEntry();
                }
            }
        }
        let codex: SessionCleanupEntryResult["codex"] = { status: "skipped" };
        if (platform.status === "deleted") {
            const needsArchive = target.provider === "codex" && Boolean(target.codexThread);
            if (!needsArchive) {
                codex = { status: "skipped" };
                if (entry && entry.codexArchive !== "skipped") {
                    entry.codexArchive = "skipped";
                    entry.failureStage = null;
                    entry.failureMessage = "";
                    await persistEntry();
                }
            } else if (entry?.codexArchive === "archived") {
                codex = { status: "archived", threadId: target.codexThread?.threadId };
            } else if (target.codexThread) {
                try {
                    await options.archiveCodex(target.codexThread.threadId, target.codexThread.serviceId);
                    codex = { status: "archived", threadId: target.codexThread.threadId };
                    if (entry) {
                        entry.codexArchive = "archived";
                        entry.failureStage = null;
                        entry.failureMessage = "";
                        await persistEntry();
                    }
                } catch (error) {
                    const message = cleanupErrorMessage(error, "Codex 线程归档失败");
                    codex = { status: "failed", threadId: target.codexThread.threadId, error: message };
                    failures.push({ sessionId: target.sessionId, provider: target.provider, title: target.title, stage: "codex_archive", targetId: target.codexThread.threadId, message });
                    if (entry) {
                        entry.codexArchive = "failed";
                        entry.failureStage = "codex_archive";
                        entry.failureMessage = message;
                        await persistEntry();
                    }
                }
            }
        }
        const removed = platform.status === "deleted" && codex.status !== "failed";
        if (removed) {
            removedSessionIds.push(target.sessionId);
            if (ledger) await ledger.remove(options.projectId, target.sessionId);
        }
        results.push({ sessionId: target.sessionId, provider: target.provider, title: target.title, platform, codex, removed });
    }
    return { removedSessionIds, failures, results };
}

const emptySessionCleanupResult = (): SessionCleanupResult => ({ removedSessionIds: [], failures: [], results: [] });

/** 带在途去重的删除执行器：重复点击/并发调用同一会话只发起一次远端清理，完成后释放占用；台账命中时只重试未完成步骤。 */
export async function executeRemovedSessionCleanup(options: {
    sessions: CanvasAssistantSession[];
    ids: string[];
    mode: CanvasAgentSessionProvider;
    projectId: string;
    inFlight: Set<string>;
    archiveCodex: (threadId: string, serviceId?: string) => Promise<void>;
    deleteApiConversation: (projectId: string, conversationId: string) => Promise<void>;
    ledger?: SessionCleanupLedger;
}): Promise<{ attempted: boolean; result: SessionCleanupResult }> {
    const ledger = options.ledger ?? sessionCleanupLedger;
    const uniqueIds = Array.from(new Set(options.ids.filter((id) => typeof id === "string" && id.trim())));
    const runnableIds = uniqueIds.filter((id) => !options.inFlight.has(id));
    const targets = collectRemovedSessionTargets(options.sessions, runnableIds, options.mode);
    // 已有会话目标在首个 await 前同步占用在途集合，保证重复点击并发调用只发起一次远端清理。
    const claimedIds = new Set<string>(targets.sessionIds);
    for (const id of claimedIds) options.inFlight.add(id);
    try {
        // 本地会话已不在列表但台账里仍有未完成清理时，按台账保存的线程归属继续收尾。
        const pendingEntries = (await ledger.list(options.projectId)).filter((entry) => entry.provider === options.mode
            && runnableIds.includes(entry.sessionId) && !targets.sessionIds.includes(entry.sessionId) && !options.inFlight.has(entry.sessionId));
        for (const entry of pendingEntries) {
            targets.sessionIds.push(entry.sessionId);
            targets.targets.push(ledgerEntryToTarget(entry));
            claimedIds.add(entry.sessionId);
            options.inFlight.add(entry.sessionId);
        }
        if (!targets.targets.length) return { attempted: false, result: emptySessionCleanupResult() };
        const result = await cleanupRemovedSessions({
            targets,
            projectId: options.projectId,
            archiveCodex: options.archiveCodex,
            deleteApiConversation: options.deleteApiConversation,
            ledger,
        });
        return { attempted: true, result };
    } finally {
        for (const id of claimedIds) options.inFlight.delete(id);
    }
}

/** 刷新/重启/双窗口后恢复所有未完成台账：只重试未完成步骤，完整成功后清理台账条目。 */
export async function executePendingSessionCleanups(options: {
    projectId: string;
    provider?: SessionCleanupProvider;
    inFlight: Set<string>;
    archiveCodex: (threadId: string, serviceId?: string) => Promise<void>;
    deleteApiConversation: (projectId: string, conversationId: string) => Promise<void>;
    ledger?: SessionCleanupLedger;
}): Promise<{ attempted: boolean; result: SessionCleanupResult }> {
    const ledger = options.ledger ?? sessionCleanupLedger;
    const entries = (await ledger.list(options.projectId)).filter((entry) => (!options.provider || entry.provider === options.provider) && !options.inFlight.has(entry.sessionId));
    if (!entries.length) return { attempted: false, result: emptySessionCleanupResult() };
    const targets: RemovedSessionTargets = {
        sessionIds: entries.map((entry) => entry.sessionId),
        targets: entries.map(ledgerEntryToTarget),
    };
    for (const id of targets.sessionIds) options.inFlight.add(id);
    try {
        const result = await cleanupRemovedSessions({
            targets,
            projectId: options.projectId,
            archiveCodex: options.archiveCodex,
            deleteApiConversation: options.deleteApiConversation,
            ledger,
        });
        return { attempted: true, result };
    } finally {
        for (const id of targets.sessionIds) options.inFlight.delete(id);
    }
}

/** 删除成功后更新会话列表：只移除已成功项；当前会话被删时切到同模式有效会话，否则创建空白会话。 */
export function nextSessionsAfterRemoval(
    sessions: CanvasAssistantSession[],
    activeSessionId: string | null,
    mode: CanvasAgentSessionProvider,
    removedSessionIds: string[],
    createBlank: () => CanvasAssistantSession,
): { sessions: CanvasAssistantSession[]; activeSessionId: string } {
    const removed = new Set(removedSessionIds);
    const remaining = sessions.filter((session) => !removed.has(session.id));
    const sameMode = (session: CanvasAssistantSession) => (isCodexCanvasAgentSession(session) ? "codex" : "api") === mode;
    if (activeSessionId && remaining.some((session) => session.id === activeSessionId)) {
        return { sessions: remaining, activeSessionId };
    }
    const nextActive = remaining.find(sameMode);
    if (nextActive) return { sessions: remaining, activeSessionId: nextActive.id };
    const blank = createBlank();
    return { sessions: [blank, ...remaining], activeSessionId: blank.id };
}

export function validateSessionTitle(raw: string): { ok: true; title: string } | { ok: false; message: string } {
    const title = raw.trim();
    if (!title) return { ok: false, message: "会话标题不能为空" };
    return { ok: true, title };
}

/** 重命名只更新标题与 updatedAt，不改会话 ID/线程 ID；持久化失败时回滚原标题并抛出可展示错误。 */
export async function persistSessionRename(input: {
    title: string;
    currentTitle: string;
    applyTitle: (title: string) => void;
    persist: () => Promise<void>;
}): Promise<{ changed: boolean; title: string }> {
    const validation = validateSessionTitle(input.title);
    if (!validation.ok) throw new Error(validation.message);
    if (validation.title === input.currentTitle.trim()) return { changed: false, title: validation.title };
    input.applyTitle(validation.title);
    try {
        await input.persist();
        return { changed: true, title: validation.title };
    } catch (error) {
        input.applyTitle(input.currentTitle);
        throw new Error(`会话标题保存失败：${cleanupErrorMessage(error, "请稍后重试")}`);
    }
}

export function isSessionRunning(session: CanvasAssistantSession | null | undefined, activeSessionId?: string | null, activeRun?: boolean): boolean {
    if (!session) return false;
    if (activeRun && activeSessionId === session.id) return true;
    if (session.messages.some((message) => message.status === "thinking" || message.status === "running" || message.status === "waiting")) return true;
    return isApiCanvasAgentSession(session) && Boolean(session.runId);
}

/** 落盘投影：API 会话不保存任何浏览器循环/协议状态字段。 */
export function projectSessionForStorage(session: CanvasAssistantSession): CanvasAssistantSession {
    if (isCodexCanvasAgentSession(session)) {
        return {
            id: session.id, provider: "codex", title: session.title, messages: session.messages,
            ...(session.activeSkills ? { activeSkills: session.activeSkills } : {}),
            ...(session.contextUsage ? { contextUsage: session.contextUsage } : {}),
            ...(session.codexThreadId ? { codexThreadId: session.codexThreadId } : {}),
            ...(session.codexServiceId ? { codexServiceId: session.codexServiceId } : {}),
            ...(session.codexModel ? { codexModel: session.codexModel } : {}),
            ...(session.codexEffort ? { codexEffort: session.codexEffort } : {}),
            agentState: session.agentState || defaultAgentState(),
            createdAt: session.createdAt, updatedAt: session.updatedAt,
        };
    }
    const retryContexts = session.retryContexts ? normalizeRetryContexts(session.retryContexts, session.messages) : undefined;
    return {
        id: session.id, provider: "api", uiSchema: 2, title: session.title, messages: session.messages,
        ...(session.activeSkills ? { activeSkills: session.activeSkills } : {}),
        ...(session.contextUsage ? { contextUsage: session.contextUsage } : {}),
        ...(session.runId ? { runId: session.runId } : {}),
        lastEventSeq: session.lastEventSeq || 0,
        ...(session.thinkingLevel ? { thinkingLevel: session.thinkingLevel } : {}),
        ...(retryContexts ? { retryContexts } : {}),
        createdAt: session.createdAt, updatedAt: session.updatedAt,
    };
}
