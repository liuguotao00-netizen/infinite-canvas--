import PQueue from "p-queue";
import type { StateStorage } from "zustand/middleware";

import type { CanvasStorageDocument } from "@/features/canvas/lib/merge";
import { parseCanvasStorageDocument, serializeCanvasStorageDocument } from "@/features/canvas/lib/merge";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/shared/lib/user-scope";
import { CANVAS_DOCUMENT_RECOVERY_EVENT } from "@/shared/lib/storage-events";
import type { CanvasProject } from "@/shared/types/canvas";

type LocalCanvasDocumentLockOptions = {
    requireCrossRealmLock?: boolean;
};

type LocalCanvasDocumentStore = {
    readonly scope: string;
    read(fallbackProjects?: CanvasProject[]): Promise<CanvasStorageDocument>;
    write(document: CanvasStorageDocument): Promise<void>;
    remove(): Promise<void>;
    withLock<T>(operation: () => Promise<T>, options?: LocalCanvasDocumentLockOptions): Promise<T>;
};

type AsyncStorageLock = {
    request<T>(name: string, callback: () => Promise<T>): Promise<T>;
};

const RECOVERY_KEY_SUFFIX = ":recovery";

// 每个 scope+存储键一个 p-queue（并发 1）负责同标签串行；跨标签由 navigator.locks 互斥。
const documentQueues = new Map<string, PQueue>();

export function hasLocalCanvasDocumentLock(scope: string, storageKey: string) {
    const queue = documentQueues.get(`${scope}\0${storageKey}`);
    return Boolean(queue && (queue.size > 0 || queue.pending > 0));
}

function runWithBrowserDocumentLock<T>(scope: string, operation: () => Promise<T>, options: LocalCanvasDocumentLockOptions = {}) {
    const locks = typeof navigator !== "undefined" ? (navigator.locks as AsyncStorageLock | undefined) : undefined;
    if (options.requireCrossRealmLock && typeof window !== "undefined" && typeof document !== "undefined" && !locks?.request) {
        return Promise.reject(new Error("当前环境不支持跨标签画布锁，无法确认生成落盘"));
    }
    if (locks?.request) return locks.request(`mfncanvas:canvas-store:${scope}`, operation);
    return operation();
}

/**
 * 当前 schema 解析失败时的恢复备份：
 * - 原始字符串写入 `<storageKey>:recovery` 有限备份（保留最近 3 份），不静默删除原文档；
 * - 通过 CustomEvent 通知 UI 提示存在本地恢复备份；
 * - 备份写入失败向上抛出，避免丢失唯一恢复线索。
 */
export async function quarantineCorruptCanvasDocument(storage: StateStorage, storageKey: string, raw: string, cause: unknown) {
    const backupKey = `${storageKey}${RECOVERY_KEY_SUFFIX}`;
    let backups: Array<{ raw: string; savedAt: string; error?: string }> = [];
    const previous = await storage.getItem(backupKey);
    if (previous) {
        try {
            const parsed: unknown = JSON.parse(previous);
            if (Array.isArray(parsed)) {
                backups = parsed.filter((item): item is { raw: string; savedAt: string; error?: string } =>
                    Boolean(item && typeof item === "object" && typeof (item as { raw?: unknown }).raw === "string"),
                );
            }
        } catch {
            backups = [];
        }
    }
    const error = cause instanceof Error ? cause.message : cause === undefined ? undefined : String(cause);
    backups = [...backups.slice(-2), { raw, savedAt: new Date().toISOString(), ...(error ? { error } : {}) }];
    await storage.setItem(backupKey, JSON.stringify(backups));
    if (typeof window !== "undefined") {
        window.dispatchEvent(new CustomEvent(CANVAS_DOCUMENT_RECOVERY_EVENT, { detail: { storageKey, error } }));
    }
}

/**
 * 画布本地 durable 文档存储：
 * - 使用 p-queue（并发 1）串行化同标签读改写，替代手写 Promise tail 链；
 * - 使用浏览器原生 navigator.locks 做跨标签互斥；
 * - 进入队列与拿到跨标签锁后都校验账号 session 版本（epoch）与 scope，切号后旧写入直接 Abort；
 * - 读取失败/解析失败保留 recovery 备份并提示，写入失败向上抛出由上层保持 dirty/重试。
 */
export function createLocalCanvasDocumentStore(scope: string, storageKey: string): LocalCanvasDocumentStore {
    const storage = scopedIndexedDbStorage(scope);
    const lockKey = `${scope}\0${storageKey}`;

    const queueFor = () => {
        let queue = documentQueues.get(lockKey);
        if (!queue) {
            queue = new PQueue({ concurrency: 1 });
            documentQueues.set(lockKey, queue);
        }
        return queue;
    };

    return {
        scope,
        async read(fallbackProjects: CanvasProject[] = []) {
            const raw = await storage.getItem(storageKey);
            try {
                return parseCanvasStorageDocument(raw, fallbackProjects);
            } catch (error) {
                // 保留 recovery 备份并提示，不静默删除原文档；内存回退到传入快照继续启动。
                console.warn("画布本地文档无法按当前 schema 解析，已保留恢复备份", { scope, storageKey, error });
                if (typeof raw === "string" && raw) await quarantineCorruptCanvasDocument(storage, storageKey, raw, error);
                return parseCanvasStorageDocument(null, fallbackProjects);
            }
        },
        async write(document: CanvasStorageDocument) {
            await storage.setItem(storageKey, serializeCanvasStorageDocument(document));
        },
        async remove() {
            await storage.removeItem(storageKey);
        },
        withLock<T>(operation: () => Promise<T>, options: LocalCanvasDocumentLockOptions = {}) {
            // 调用时捕获当前账号 session（epoch），排队/等待跨标签锁期间切号要中止旧写入。
            const session = captureUserSession();
            const queue = queueFor();
            const pending = queue.add(async () => {
                assertCurrentUserSession(session);
                if (getActiveUserScope() !== scope) {
                    throw new DOMException("账号已切换，已停止旧账号画布写入", "AbortError");
                }
                return runWithBrowserDocumentLock(
                    scope,
                    async () => {
                        assertCurrentUserSession(session);
                        if (getActiveUserScope() !== scope) {
                            throw new DOMException("账号已切换，已停止旧账号画布写入", "AbortError");
                        }
                        return operation();
                    },
                    options,
                );
            }) as Promise<T>;
            void pending
                .finally(() => {
                    if (queue.size === 0 && queue.pending === 0 && documentQueues.get(lockKey) === queue) documentQueues.delete(lockKey);
                })
                .catch(() => undefined);
            return pending;
        },
    };
}
