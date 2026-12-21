import { createIdbStore } from "@/shared/lib/idb-store";
import { createScopedIdbStore } from "@/shared/lib/scoped-idb-store";

const tombstoneStore = createScopedIdbStore(createIdbStore("mfncanvas", "generation_history_tombstones"));

type TombstoneRecord = { id: string; hiddenAt: number };

const memoryKeys = new Set<string>();
let loadedScope = "";

function normalizeKeys(keys: Array<string | null | undefined>) {
    return Array.from(new Set(keys.map((key) => key?.trim()).filter((key): key is string => Boolean(key))));
}

/** 从当前账号 IndexedDB 加载墓碑，供同步合并与轮询过滤。 */
async function loadGenerationHistoryTombstones() {
    const keys = await tombstoneStore.keys();
    memoryKeys.clear();
    keys.forEach((key) => memoryKeys.add(key));
    loadedScope = "loaded";
    return memoryKeys;
}

export async function ensureGenerationHistoryTombstonesLoaded() {
    if (loadedScope === "loaded") return memoryKeys;
    return loadGenerationHistoryTombstones();
}

/** 写入墓碑：用户确认隐藏/删除后立刻生效，阻止迟到同步复活。 */
export async function writeGenerationHistoryTombstones(keys: Array<string | null | undefined>) {
    const next = normalizeKeys(keys);
    const hiddenAt = Date.now();
    await Promise.all(
        next.map(async (id) => {
            memoryKeys.add(id);
            await tombstoneStore.setItem<TombstoneRecord>(id, { id, hiddenAt });
        }),
    );
}

export function isGenerationHistoryTombstoned(keys: Array<string | null | undefined>) {
    return normalizeKeys(keys).some((key) => memoryKeys.has(key));
}

export function filterTombstonedGenerationHistory<T>(items: T[], identityKeys: (item: T) => Array<string | null | undefined>) {
    return items.filter((item) => !isGenerationHistoryTombstoned(identityKeys(item)));
}

/** 测试重置内存墓碑；不清理 IndexedDB。 */
export function resetGenerationHistoryTombstoneMemory() {
    memoryKeys.clear();
    loadedScope = "";
}
