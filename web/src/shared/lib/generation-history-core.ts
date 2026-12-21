import type { AiConfig } from "@/shared/lib/model-config-pure";

/** 生成历史共享内核：时间解析、渠道解析、状态投影、去重合并与 IndexedDB 持久化。 */

type GenerationRuntimeStatus = "loading" | "pending" | "success" | "error" | "stopped" | "stopping";

export function uniqueIdentityKeys(values: Array<string | null | undefined>): string[] {
    return Array.from(new Set(values.map((value) => value?.trim()).filter((value): value is string => Boolean(value))));
}

/** 解析任务/日志时间戳：支持秒、毫秒与字符串日期，非法返回 0。 */
export function parseGenerationTimestamp(value: unknown): number {
    if (typeof value === "number") return value > 1e12 ? value : value * 1000;
    if (typeof value !== "string" || !value.trim()) return 0;
    const numeric = Number(value);
    if (Number.isFinite(numeric)) return numeric > 1e12 ? numeric : numeric * 1000;
    const parsed = Date.parse(value);
    return Number.isFinite(parsed) ? parsed : 0;
}

export function generationTaskChannelId(task?: { userChannelId?: string | null; channelId?: string | null } | null): string {
    return task?.userChannelId || task?.channelId || "";
}

/** 在公开渠道目录中解析模型所属渠道，优先使用仍支持该模型的候选 ID。 */
export function resolveGenerationChannelId(
    config: Pick<AiConfig, "publicChannels">,
    model: string,
    ...preferredIds: Array<string | undefined>
): string {
    const channels = (config.publicChannels || []).map((channel) => ({ id: channel.id || "", models: channel.models || [] }));
    for (const id of preferredIds) {
        const channelId = (id || "").trim();
        if (channelId && channels.some((channel) => channel.id === channelId && channel.models.includes(model))) return channelId;
    }
    return channels.find((channel) => channel.models.includes(model))?.id || "";
}

type GenerationLogStatusProjection<TStatus extends string> = {
    status: TStatus;
    rejectedSuccess: boolean;
};

/**
 * 统一成功态投影：运行时判定为 success 但缺少持久媒体引用时，降级为失败并标记 rejectedSuccess。
 */
export function projectGenerationLogStatus<TStatus extends string>(input: {
    status: TStatus;
    runtimeStatus: (status: string) => GenerationRuntimeStatus;
    hasInvalidDurableSuccess: boolean;
    errorStatus: TStatus;
}): GenerationLogStatusProjection<TStatus> {
    if (input.runtimeStatus(input.status) !== "success" || !input.hasInvalidDurableSuccess) {
        return { status: input.status, rejectedSuccess: false };
    }
    return { status: input.errorStatus, rejectedSuccess: true };
}

/** 持久化媒体 URL：存在 storageKey 时清空运行时地址；无 storageKey 时可按规则丢弃临时地址。 */
export function serializeGenerationMediaUrl(input: {
    url?: string;
    storageKey?: string;
    clearWithoutStorageKey?: (url: string) => boolean;
}): string {
    const key = input.storageKey?.trim() || "";
    if (key) return "";
    const url = input.url || "";
    if (input.clearWithoutStorageKey && input.clearWithoutStorageKey(url)) return "";
    return url;
}

type GenerationHistoryStore = {
    getItem<T>(key: string): Promise<T | null>;
    setItem<T>(key: string, value: T): Promise<T | void>;
    removeItem(key: string): Promise<void>;
    clear(): Promise<void>;
    keys(): Promise<string[]>;
};

export async function persistStoredGenerationHistory<T>(input: {
    store: GenerationHistoryStore;
    entries: T[];
    keyOf: (entry: T) => string;
    serialize: (entry: T) => T;
}): Promise<void> {
    if (typeof window === "undefined" || !input.entries.length) return;
    await Promise.all(
        input.entries.map(async (entry) => {
            const key = input.keyOf(entry);
            const serialized = input.serialize(entry);
            const current = await input.store.getItem<T>(key);
            if (current && JSON.stringify(current) === JSON.stringify(serialized)) return;
            await input.store.setItem(key, serialized);
        }),
    );
}

export async function replaceStoredGenerationHistory<T>(input: {
    store: GenerationHistoryStore;
    entries: T[];
    keyOf: (entry: T) => string;
    serialize: (entry: T) => T;
    strategy: "clear" | "prune";
    afterReplace?: (entries: T[]) => Promise<void>;
}): Promise<void> {
    if (typeof window === "undefined") return;
    if (input.strategy === "clear") {
        await input.store.clear();
    } else {
        const keep = new Set(input.entries.map(input.keyOf));
        const keys = await input.store.keys();
        await Promise.all(keys.filter((key) => !keep.has(key)).map((key) => input.store.removeItem(key)));
    }
    await persistStoredGenerationHistory({ store: input.store, entries: input.entries, keyOf: input.keyOf, serialize: input.serialize });
    await input.afterReplace?.(input.entries);
}

/** 通用历史去重：按身份键归并重复项，由调用方提供择优与字段合并策略。 */
export function dedupeGenerationEntries<T>(input: {
    entries: T[];
    identityKeys: (entry: T) => string[];
    preferIncoming: (incoming: T, current: T) => boolean;
    merge: (primary: T, duplicate: T) => T;
    sort?: (left: T, right: T) => number;
}): T[] {
    const merged: T[] = [];
    const byKey = new Map<string, number>();
    for (const entry of input.entries) {
        const keys = uniqueIdentityKeys(input.identityKeys(entry));
        const index = keys.map((key) => byKey.get(key)).find((value): value is number => value !== undefined);
        if (index === undefined) {
            merged.push(entry);
            keys.forEach((key) => byKey.set(key, merged.length - 1));
            continue;
        }
        const current = merged[index]!;
        const primary = input.preferIncoming(entry, current) ? entry : current;
        const duplicate = primary === entry ? current : entry;
        const next = input.merge(primary, duplicate);
        merged[index] = next;
        uniqueIdentityKeys([...input.identityKeys(current), ...input.identityKeys(entry), ...input.identityKeys(next)]).forEach((key) =>
            byKey.set(key, index),
        );
    }
    return input.sort ? [...merged].sort(input.sort) : merged;
}

/** 远端与本地历史合并：归一化 → 保留未同步本地项 → 去重排序。 */
export async function mergeRemoteLocalGenerationHistory<T>(input: {
    remoteLogs: T[];
    localLogs: T[];
    normalize: (log: T) => Promise<T | null>;
    identityKeys: (log: T) => string[];
    shouldPreserveLocal: (log: T, remoteKeys: Set<string>) => boolean;
    dedupe: (logs: T[]) => T[];
}): Promise<T[]> {
    const normalizeMany = async (logs: T[]): Promise<T[]> => {
        const values = await Promise.all(logs.map((log) => input.normalize(log)));
        const result: T[] = [];
        for (const value of values) {
            if (value !== null && value !== undefined) result.push(value as T);
        }
        return result;
    };
    const normalizedRemote = await normalizeMany(input.remoteLogs);
    const normalizedLocal = await normalizeMany(input.localLogs);
    const remoteKeys = new Set(normalizedRemote.flatMap(input.identityKeys));
    const preservedLocal = normalizedLocal.filter((log) => input.shouldPreserveLocal(log, remoteKeys));
    return input.dedupe([...normalizedRemote, ...preservedLocal]);
}
