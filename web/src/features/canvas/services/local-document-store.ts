import PQueue from "p-queue";
import type { StateStorage } from "zustand/middleware";

import { normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";
import type { CanvasStorageDocument } from "@/features/canvas/lib/merge";
import { parseCanvasStorageDocument, serializeCanvasStorageDocument } from "@/features/canvas/lib/merge";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/shared/lib/user-scope";
import { CANVAS_DOCUMENT_RECOVERY_EVENT } from "@/shared/lib/storage-events";
import type { CanvasProject } from "@/shared/types/canvas";

type LocalCanvasDocumentLockOptions = {
    requireCrossRealmLock?: boolean;
};

type LocalCanvasWriteOptions = {
    /** 本次实际变更的 projectId 集合；提供时仅序列化并写入这些分键，跳过未变更画布。 */
    dirtyProjectIds?: ReadonlySet<string>;
    /** 本次删除的 projectId 集合；写入完成后删除对应分键。 */
    removedProjectIds?: ReadonlySet<string>;
};

type LocalCanvasDocumentStore = {
    readonly scope: string;
    read(fallbackProjects?: CanvasProject[]): Promise<CanvasStorageDocument>;
    write(document: CanvasStorageDocument, options?: LocalCanvasWriteOptions): Promise<void>;
    remove(): Promise<void>;
    withLock<T>(operation: () => Promise<T>, options?: LocalCanvasDocumentLockOptions): Promise<T>;
};

type AsyncStorageLock = {
    request<T>(name: string, callback: () => Promise<T>): Promise<T>;
};

type ShardedStorage = StateStorage & {
    setItems?: (entries: Array<[string, string]>) => Promise<void>;
};

type ShardedCanvasIndex = {
    format: "sharded-v1";
    version: number;
    storageRevision: number;
    savedAt?: string;
    journalTokens?: Record<string, number>;
    tombstones: CanvasStorageDocument["tombstones"];
    projectIds: string[];
};

const RECOVERY_KEY_SUFFIX = ":recovery";
const SHARDED_FORMAT = "sharded-v1";

export function canvasLocalProjectKey(storageKey: string, projectId: string) {
    return `${storageKey}:project:${projectId}`;
}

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
async function quarantineCorruptCanvasDocument(storage: StateStorage, storageKey: string, raw: string, cause: unknown) {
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

function parseShardedIndex(raw: string): ShardedCanvasIndex | null {
    const parsed = JSON.parse(raw) as Partial<ShardedCanvasIndex> | null;
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed) || parsed.format !== SHARDED_FORMAT) return null;
    if (
        typeof parsed.version !== "number" ||
        typeof parsed.storageRevision !== "number" ||
        !Number.isFinite(parsed.storageRevision) ||
        !Array.isArray(parsed.projectIds) ||
        !parsed.tombstones ||
        typeof parsed.tombstones !== "object" ||
        Array.isArray(parsed.tombstones)
    ) {
        throw new Error("画布分键索引格式无效");
    }
    const projectIds = parsed.projectIds.filter((id): id is string => typeof id === "string" && id.trim().length > 0);
    if (projectIds.length !== parsed.projectIds.length) throw new Error("画布分键索引包含非法项目 ID");
    return {
        format: SHARDED_FORMAT,
        version: parsed.version,
        storageRevision: parsed.storageRevision,
        ...(parsed.savedAt ? { savedAt: parsed.savedAt } : {}),
        ...(parsed.journalTokens ? { journalTokens: { ...parsed.journalTokens } } : {}),
        tombstones: parsed.tombstones,
        projectIds: [...new Set(projectIds)],
    };
}

function validateShardedProject(raw: string, expectedId: string): CanvasProject {
    const parsed = JSON.parse(raw) as Partial<CanvasProject> | null;
    if (
        !parsed ||
        typeof parsed !== "object" ||
        Array.isArray(parsed) ||
        parsed.id !== expectedId ||
        !Array.isArray(parsed.nodes) ||
        !Array.isArray(parsed.connections)
    ) {
        throw new Error(`画布分键内容无效：${expectedId}`);
    }
    return normalizeCanvasProject(parsed as CanvasProject);
}

/**
 * 画布本地 durable 文档存储（按 projectId 分键）：
 * - 索引键 `storageKey` 仅保存轻量元数据与 `projectIds`；
 * - 每个画布正文独立落 `<storageKey>:project:<projectId>`；
 * - 写入时仅序列化脏画布并通过单事务 `setItems` 原子提交脏分键 + 轻量索引键；
 * - 使用 p-queue（并发 1）串行化同标签读改写，navigator.locks 跨标签互斥。
 */
export function createLocalCanvasDocumentStore(scope: string, storageKey: string): LocalCanvasDocumentStore {
    const storage = scopedIndexedDbStorage(scope) as ShardedStorage;
    const lockKey = `${scope}\0${storageKey}`;

    const queueFor = () => {
        let queue = documentQueues.get(lockKey);
        if (!queue) {
            queue = new PQueue({ concurrency: 1 });
            documentQueues.set(lockKey, queue);
        }
        return queue;
    };

    const readExistingIndexIds = async (): Promise<string[]> => {
        try {
            const raw = await storage.getItem(storageKey);
            if (!raw) return [];
            const index = parseShardedIndex(raw);
            return index ? index.projectIds : [];
        } catch {
            return [];
        }
    };

    return {
        scope,
        async read(fallbackProjects: CanvasProject[] = []) {
            const raw = await storage.getItem(storageKey);
            if (!raw) return parseCanvasStorageDocument(null, fallbackProjects);
            try {
                const index = parseShardedIndex(raw);
                if (!index) {
                    return parseCanvasStorageDocument(raw, fallbackProjects);
                }
                const projectRaws = await Promise.all(index.projectIds.map((id) => storage.getItem(canvasLocalProjectKey(storageKey, id))));
                const projects: CanvasProject[] = [];
                for (let i = 0; i < index.projectIds.length; i += 1) {
                    const projectId = index.projectIds[i]!;
                    const projectRaw = projectRaws[i];
                    if (!projectRaw) throw new Error(`缺少画布分键数据：${projectId}`);
                    projects.push(validateShardedProject(projectRaw, projectId));
                }
                const normalized = parseCanvasStorageDocument(
                    serializeCanvasStorageDocument({
                        state: { projects: [] },
                        version: index.version,
                        storageRevision: index.storageRevision,
                        savedAt: index.savedAt,
                        journalTokens: index.journalTokens,
                        tombstones: index.tombstones,
                    }),
                );
                return { ...normalized, state: { projects } };
            } catch (error) {
                // 保留 recovery 备份并提示，不静默删除原文档；内存回退到传入快照继续启动。
                console.warn("画布本地文档无法按当前 schema 解析，已保留恢复备份", { scope, storageKey, error });
                if (typeof raw === "string" && raw) await quarantineCorruptCanvasDocument(storage, storageKey, raw, error);
                return parseCanvasStorageDocument(null, fallbackProjects);
            }
        },
        async write(document: CanvasStorageDocument, options: LocalCanvasWriteOptions = {}) {
            const projects = document.state.projects;
            const currentIds = projects.map((project) => project.id);
            const currentIdSet = new Set(currentIds);
            const index: ShardedCanvasIndex = {
                format: SHARDED_FORMAT,
                version: document.version,
                storageRevision: document.storageRevision,
                ...(document.savedAt ? { savedAt: document.savedAt } : {}),
                ...(document.journalTokens ? { journalTokens: { ...document.journalTokens } } : {}),
                tombstones: document.tombstones,
                projectIds: currentIds,
            };

            const dirtyIds = options.dirtyProjectIds;
            const entries: Array<[string, string]> = [];
            for (const project of projects) {
                if (!dirtyIds || dirtyIds.has(project.id)) {
                    entries.push([canvasLocalProjectKey(storageKey, project.id), JSON.stringify(project)]);
                }
            }
            entries.push([storageKey, JSON.stringify(index)]);

            let removedIds: string[];
            if (options.removedProjectIds) {
                removedIds = [...options.removedProjectIds].filter((id) => !currentIdSet.has(id));
            } else {
                const previousIds = await readExistingIndexIds();
                removedIds = previousIds.filter((id) => !currentIdSet.has(id));
            }

            if (typeof storage.setItems === "function") {
                await storage.setItems(entries);
            } else {
                for (const [key, value] of entries) await storage.setItem(key, value);
            }
            for (const removedId of removedIds) {
                await storage.removeItem(canvasLocalProjectKey(storageKey, removedId));
            }
        },
        async remove() {
            const previousIds = await readExistingIndexIds();
            for (const projectId of previousIds) {
                await storage.removeItem(canvasLocalProjectKey(storageKey, projectId));
            }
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
