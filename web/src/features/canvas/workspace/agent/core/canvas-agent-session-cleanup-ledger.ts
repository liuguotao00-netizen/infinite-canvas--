import { createIdbStore } from "@/shared/lib/idb-store";
import { createScopedIdbStore } from "@/shared/lib/scoped-idb-store";

/** 会话清理步骤状态：平台会话删除与 Codex 线程归档分别持久化，刷新/重启/双窗口只重试未完成步骤。 */
export type SessionCleanupProvider = "api" | "codex";
type SessionCleanupCodexState = "pending" | "archived" | "skipped" | "failed";
export type SessionCleanupLedgerStage = "platform_delete" | "codex_archive";

export type SessionCleanupLedgerEntry = {
    projectId: string;
    /** 平台会话与本地会话的唯一统一标识（不再维护冗余 conversationId 双字段）。 */
    sessionId: string;
    provider: SessionCleanupProvider;
    title: string;
    codexThread?: { threadId: string; serviceId?: string };
    platformDeleted: boolean;
    codexArchive: SessionCleanupCodexState;
    failureStage: SessionCleanupLedgerStage | null;
    failureMessage: string;
    updatedAt: string;
};

type LedgerKeyValueStore = {
    getItem<T>(key: string): Promise<T | null>;
    setItem<T>(key: string, value: T): Promise<T>;
    removeItem(key: string): Promise<void>;
    iterate<T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U): Promise<U>;
};

export type SessionCleanupLedger = {
    get(projectId: string, sessionId: string): Promise<SessionCleanupLedgerEntry | null>;
    put(entry: SessionCleanupLedgerEntry): Promise<void>;
    remove(projectId: string, sessionId: string): Promise<void>;
    list(projectId: string): Promise<SessionCleanupLedgerEntry[]>;
};

const LEDGER_PREFIX = "session_cleanup:";

function ledgerKey(projectId: string, sessionId: string) {
    return `${LEDGER_PREFIX}${encodeURIComponent(projectId)}:${encodeURIComponent(sessionId)}`;
}

function isLedgerEntry(value: unknown): value is SessionCleanupLedgerEntry {
    if (!value || typeof value !== "object") return false;
    const entry = value as Partial<SessionCleanupLedgerEntry>;
    return typeof entry.projectId === "string" && typeof entry.sessionId === "string"
        && (entry.provider === "api" || entry.provider === "codex")
        && typeof entry.platformDeleted === "boolean"
        && ["pending", "archived", "skipped", "failed"].includes(String(entry.codexArchive));
}

/**
 * 账号作用域会话清理台账：底层键带账号 scope 前缀，同一浏览器窗口/刷新/重启共享；
 * 会话 ID 永久唯一不可复用，条目按项目 + 会话 ID 定位，完整成功后删除；存储失败显式抛出，不静默假成功。
 */
export function createSessionCleanupLedger(store: LedgerKeyValueStore): SessionCleanupLedger {
    return {
        get: async (projectId, sessionId) => {
            const stored = await store.getItem<unknown>(ledgerKey(projectId, sessionId));
            return isLedgerEntry(stored) ? stored : null;
        },
        put: async (entry) => {
            await store.setItem(ledgerKey(entry.projectId, entry.sessionId), entry);
        },
        remove: async (projectId, sessionId) => {
            await store.removeItem(ledgerKey(projectId, sessionId));
        },
        list: async (projectId) => {
            const prefix = `${LEDGER_PREFIX}${encodeURIComponent(projectId)}:`;
            const entries: SessionCleanupLedgerEntry[] = [];
            await store.iterate<unknown, void>((value, key) => {
                if (key.startsWith(prefix) && isLedgerEntry(value)) entries.push(value);
            });
            return entries.sort((left, right) => left.sessionId.localeCompare(right.sessionId));
        },
    };
}

/** 默认持久化台账：IndexedDB `mfncanvas::agent_session_cleanup` + 当前账号 scope。 */
export const sessionCleanupLedger: SessionCleanupLedger = createSessionCleanupLedger(
    createScopedIdbStore(createIdbStore("mfncanvas", "agent_session_cleanup")),
);
