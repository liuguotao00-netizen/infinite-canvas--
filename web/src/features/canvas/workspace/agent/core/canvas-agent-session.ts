import { nanoid } from "nanoid";

import {
    normalizeRetryContexts,
    projectSessionForStorage,
} from "@/features/canvas/lib/canvas-agent-session-storage";
import { normalizeAgentSuggestions } from "@/features/canvas/lib/canvas-agent-suggestions";
import { validateStoredContextUsage } from "@/features/canvas/lib/context-usage";
import type {
    ApiCanvasAssistantSession,
    CanvasAssistantMessage,
    CanvasAssistantSession,
} from "@/shared/types/canvas";
import {
    sessionCleanupLedger,
    type SessionCleanupLedger,
    type SessionCleanupLedgerEntry,
    type SessionCleanupLedgerStage,
    type SessionCleanupProvider,
} from "./canvas-agent-session-cleanup-ledger";

export { projectSessionForStorage };

export function isApiCanvasAgentSession(session: CanvasAssistantSession | null | undefined): session is ApiCanvasAssistantSession {
    return Boolean(session) && session?.provider === "api";
}

/** 每次新建或删除重置会话均生成全新 UUID，禁止复用已删除的 conversationId。 */
function createConversationId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
    return nanoid();
}

export function createApiCanvasAgentSession(id = createConversationId()): ApiCanvasAssistantSession {
    const now = new Date().toISOString();
    return { id, provider: "api", uiSchema: 3, title: "新对话", messages: [], lastEventSeq: 0, createdAt: now, updatedAt: now };
}

/** 会话投影规范化：仅接受新版 API 会话（uiSchema === 3），硬切丢弃旧协议或旧本地双轨会话。 */
export function normalizeAssistantSessions(raw: unknown[]): CanvasAssistantSession[] {
    const result: CanvasAssistantSession[] = [];
    raw.forEach((item) => {
        if (!item || typeof item !== "object") return;
        const source = item as Record<string, unknown>;
        if (source.provider !== "api" || source.uiSchema !== 3 || typeof source.id !== "string" || !source.id.trim() || !Array.isArray(source.messages)) return;
        if ("protocolMessages" in source || "contextCheckpoint" in source || "jsonToolFallbackMode" in source || "agentState" in source) return;
        const id = source.id;
        const title = typeof source.title === "string" && source.title ? source.title : "新对话";
        const messages = (source.messages as CanvasAssistantMessage[]).map((message) => {
            if (message?.suggestions === undefined) return message;
            const suggestions = message.role === "assistant" && message.status === "success"
                ? normalizeAgentSuggestions(message.suggestions)
                : undefined;
            return { ...message, suggestions };
        });
        const pinnedSkillIds = Array.isArray(source.pinnedSkillIds)
            ? Array.from(new Set(source.pinnedSkillIds.map((entry) => (typeof entry === "string" ? entry.trim() : "")).filter(Boolean)))
            : undefined;
        const createdAt = typeof source.createdAt === "string" ? source.createdAt : new Date().toISOString();
        const updatedAt = typeof source.updatedAt === "string" ? source.updatedAt : createdAt;
        const contextUsage = validateStoredContextUsage(source.contextUsage);
        const retryContexts = normalizeRetryContexts(source.retryContexts, messages);
        const session: ApiCanvasAssistantSession = {
            id,
            provider: "api",
            uiSchema: 3,
            title,
            messages,
            ...(pinnedSkillIds?.length ? { pinnedSkillIds } : {}),
            ...(contextUsage ? { contextUsage } : {}),
            ...(typeof source.runId === "string" && source.runId ? { runId: source.runId } : {}),
            lastEventSeq: typeof source.lastEventSeq === "number" && source.lastEventSeq > 0 ? source.lastEventSeq : 0,
            ...(typeof source.thinkingLevel === "string" && source.thinkingLevel ? { thinkingLevel: source.thinkingLevel } : {}),
            ...(retryContexts ? { retryContexts } : {}),
            createdAt,
            updatedAt,
        };
        result.push(session);
    });
    return result;
}

type RemovedSessionTarget = {
    sessionId: string;
    provider: SessionCleanupProvider;
    title: string;
};

type RemovedSessionTargets = {
    sessionIds: string[];
    targets: RemovedSessionTarget[];
};

/** 收集被删除会话需要清理的平台会话目标；只处理明确传入且存在于当前列表的会话。 */
export function collectRemovedSessionTargets(sessions: CanvasAssistantSession[], ids: string[]): RemovedSessionTargets {
    const wanted = new Set(ids);
    const targets = sessions
        .filter((session) => session.provider === "api" && wanted.has(session.id))
        .map((session) => ({
            sessionId: session.id,
            provider: "api" as const,
            title: session.title || "新对话",
        }));
    return { sessionIds: targets.map((target) => target.sessionId), targets };
}

export type SessionCleanupFailureStage = SessionCleanupLedgerStage;

export type SessionCleanupFailure = {
    sessionId: string;
    provider: SessionCleanupProvider;
    title: string;
    stage: SessionCleanupFailureStage;
    targetId: string;
    message: string;
};

type SessionCleanupEntryResult = {
    sessionId: string;
    provider: SessionCleanupProvider;
    title: string;
    platform: { status: "deleted" | "failed"; sessionId: string; error?: string };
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
        platformDeleted: false,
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
    };
}

/**
 * 逐会话清理平台会话并记录真实结果：
 * 传入持久化台账时先落台账再执行，刷新/重启/双窗口重试只补做未完成步骤，完整成功后清除台账；
 * 失败则保留该会话（removed=false）并返回明确失败阶段，调用方仅移除成功项、保留失败项可重试。
 */
export async function cleanupRemovedSessions(options: {
    targets: RemovedSessionTargets;
    projectId: string;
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
                failures.push({
                    sessionId: target.sessionId,
                    provider: target.provider,
                    title: target.title,
                    stage: "platform_delete",
                    targetId: target.sessionId,
                    message,
                });
                if (entry) {
                    entry.failureStage = "platform_delete";
                    entry.failureMessage = message;
                    await persistEntry();
                }
            }
        }
        const removed = platform.status === "deleted";
        if (removed) {
            removedSessionIds.push(target.sessionId);
            if (ledger) await ledger.remove(options.projectId, target.sessionId);
        }
        results.push({ sessionId: target.sessionId, provider: target.provider, title: target.title, platform, removed });
    }
    return { removedSessionIds, failures, results };
}

const emptySessionCleanupResult = (): SessionCleanupResult => ({ removedSessionIds: [], failures: [], results: [] });

/** 带在途去重的删除执行器：重复点击/并发调用同一会话只发起一次远端清理，完成后释放占用。 */
export async function executeRemovedSessionCleanup(options: {
    sessions: CanvasAssistantSession[];
    ids: string[];
    projectId: string;
    inFlight: Set<string>;
    deleteApiConversation: (projectId: string, conversationId: string) => Promise<void>;
    ledger?: SessionCleanupLedger;
}): Promise<{ attempted: boolean; result: SessionCleanupResult }> {
    const ledger = options.ledger ?? sessionCleanupLedger;
    const uniqueIds = Array.from(new Set(options.ids.filter((id) => typeof id === "string" && id.trim())));
    const runnableIds = uniqueIds.filter((id) => !options.inFlight.has(id));
    const targets = collectRemovedSessionTargets(options.sessions, runnableIds);
    const claimedIds = new Set<string>(targets.sessionIds);
    for (const id of claimedIds) options.inFlight.add(id);
    try {
        const pendingEntries = (await ledger.list(options.projectId)).filter(
            (entry) => runnableIds.includes(entry.sessionId) && !targets.sessionIds.includes(entry.sessionId) && !options.inFlight.has(entry.sessionId),
        );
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
    inFlight: Set<string>;
    deleteApiConversation: (projectId: string, conversationId: string) => Promise<void>;
    ledger?: SessionCleanupLedger;
}): Promise<{ attempted: boolean; result: SessionCleanupResult }> {
    const ledger = options.ledger ?? sessionCleanupLedger;
    const entries = (await ledger.list(options.projectId)).filter((entry) => !options.inFlight.has(entry.sessionId));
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
            deleteApiConversation: options.deleteApiConversation,
            ledger,
        });
        return { attempted: true, result };
    } finally {
        for (const id of targets.sessionIds) options.inFlight.delete(id);
    }
}

/** 删除成功后更新会话列表：只移除已成功项；当前会话被删时切到有效会话，否则创建空白会话。 */
export function nextSessionsAfterRemoval(
    sessions: CanvasAssistantSession[],
    activeSessionId: string | null,
    removedSessionIds: string[],
    createBlank: () => CanvasAssistantSession,
): { sessions: CanvasAssistantSession[]; activeSessionId: string } {
    const removed = new Set(removedSessionIds);
    const remaining = sessions.filter((session) => !removed.has(session.id));
    if (activeSessionId && remaining.some((session) => session.id === activeSessionId)) {
        return { sessions: remaining, activeSessionId };
    }
    const nextActive = remaining[0];
    if (nextActive) return { sessions: remaining, activeSessionId: nextActive.id };
    const blank = createBlank();
    return { sessions: [blank], activeSessionId: blank.id };
}

export function validateSessionTitle(raw: string): { ok: true; title: string } | { ok: false; message: string } {
    const title = raw.trim();
    if (!title) return { ok: false, message: "会话标题不能为空" };
    return { ok: true, title };
}

/** 重命名只更新标题与 updatedAt，不改会话 ID；持久化失败时回滚原标题并抛出可展示错误。 */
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
