import type { Asset } from "@/shared/types/asset";
import { parseAssetRecord, parseAssetRecordList } from "@/shared/lib/asset-record";

export type AssetStorageDocument = {
    state: { assets: Asset[] };
    version: number;
    storageRevision: number;
    tombstones: { assets: Record<string, number> };
};

function parseAssetStorageDocument(value: string | null, fallback: Asset[] = []): AssetStorageDocument {
    if (!value) {
        return { state: { assets: parseAssetRecordList(fallback) }, version: 0, storageRevision: 0, tombstones: { assets: {} } };
    }
    const parsed = JSON.parse(value) as { state?: { assets?: unknown }; version?: unknown; storageRevision?: unknown; tombstones?: { assets?: unknown } };
    if (!Array.isArray(parsed.state?.assets)) throw new Error("素材持久状态无效");
    return {
        state: { assets: parseAssetRecordList(parsed.state.assets) },
        version: typeof parsed.version === "number" ? parsed.version : 0,
        storageRevision: typeof parsed.storageRevision === "number" && Number.isFinite(parsed.storageRevision) ? parsed.storageRevision : 0,
        tombstones: { assets: readTombstones(parsed.tombstones?.assets) },
    };
}

type InvalidAssetRecord = { index: number; id?: string; error: string };

export function parseAssetStorageDocumentRecovering(value: string | null, fallback: Asset[] = []): { document: AssetStorageDocument; invalid: InvalidAssetRecord[] } {
    if (!value) return { document: parseAssetStorageDocument(value, fallback), invalid: [] };
    const parsed = JSON.parse(value) as { state?: { assets?: unknown }; version?: unknown; storageRevision?: unknown; tombstones?: { assets?: unknown } };
    if (!Array.isArray(parsed.state?.assets)) throw new Error("素材持久状态无效");
    const invalid: InvalidAssetRecord[] = [];
    const assets: Asset[] = [];
    parsed.state.assets.forEach((item, index) => {
        try {
            assets.push(parseAssetRecord(item));
        } catch (error) {
            const id = isRecord(item) && typeof item.id === "string" && item.id.trim() ? item.id : undefined;
            invalid.push({ index, ...(id ? { id } : {}), error: error instanceof Error ? error.message : String(error) });
        }
    });
    return {
        document: {
            state: { assets },
            version: typeof parsed.version === "number" ? parsed.version : 0,
            storageRevision: typeof parsed.storageRevision === "number" && Number.isFinite(parsed.storageRevision) ? parsed.storageRevision : 0,
            tombstones: { assets: readTombstones(parsed.tombstones?.assets) },
        },
        invalid,
    };
}

export function serializeAssetStorageDocument(document: AssetStorageDocument) {
    return JSON.stringify(document);
}

type RebaseAssetSnapshotInput = {
    document: AssetStorageDocument;
    baseAssets: Asset[];
    localAssets: Asset[];
    baseRevision: number;
    /** 仅显式用户删除操作传入：写入删除墓碑并移出本地数组（即便该 ID 未曾缓存在本地也落墓碑）。 */
    deletedIds?: ReadonlySet<string>;
    /** 缓存淘汰 / 规范 ID 换绑传入：仅在未与其他标签页新修改冲突时移出本地数组，绝不写墓碑。 */
    evictedIds?: ReadonlySet<string>;
    /** 云端权威确认存活的素材 ID：显式清除本地残留/历史误写墓碑并放行写入。 */
    clearTombstoneIds?: ReadonlySet<string>;
};

/**
 * 基于显式操作语义合并本地素材快照与最新持久化文档：
 * - 只有 `deletedIds` 允许写入 `tombstones.assets`（彻底废除“旧数组有、新数组没有即判删除”的反模式）；
 * - `evictedIds`（云端已同步缓存淘汰、临时 ID 换绑规范 ID）只清理未冲突的本地副本，绝不写墓碑；
 * - `clearTombstoneIds`（云端确认存活）无条件清除历史误写墓碑并允许写回存活素材。
 */
export function rebaseAssetSnapshot(input: RebaseAssetSnapshotInput) {
    const nextRevision = input.document.storageRevision + 1;
    const tombstones = { assets: { ...input.document.tombstones.assets } };
    const baseById = new Map(input.baseAssets.map((asset) => [asset.id, asset]));
    const localById = new Map(input.localAssets.map((asset) => [asset.id, asset]));
    const durableById = new Map(input.document.state.assets.map((asset) => [asset.id, asset]));
    const deletedIds = input.deletedIds ?? new Set<string>();
    const evictedIds = input.evictedIds ?? new Set<string>();
    const clearTombstoneIds = input.clearTombstoneIds ?? new Set<string>();
    const assets = [...input.document.state.assets];
    const positions = new Map(assets.map((asset, index) => [asset.id, index]));

    const remove = (id: string) => {
        const index = positions.get(id);
        if (index === undefined) return;
        assets.splice(index, 1);
        positions.clear();
        assets.forEach((asset, position) => positions.set(asset.id, position));
    };
    const set = (asset: Asset) => {
        const index = positions.get(asset.id);
        if (index === undefined) {
            positions.set(asset.id, assets.length);
            assets.push(asset);
        } else {
            assets[index] = asset;
        }
    };

    const allIds = new Set<string>([
        ...baseById.keys(),
        ...localById.keys(),
        ...deletedIds,
        ...evictedIds,
        ...clearTombstoneIds,
    ]);

    for (const id of allIds) {
        const base = baseById.get(id);
        const local = localById.get(id);
        const durable = durableById.get(id);

        // 1) 显式用户删除：全函数唯一允许写入删除墓碑的分支（即使该 ID 未缓存在本地也准确记墓碑）。
        if (deletedIds.has(id)) {
            remove(id);
            tombstones.assets[id] = nextRevision;
            continue;
        }

        // 2) 云端权威确认存活：优先清除可能被旧版误写或已过期的本地墓碑。
        const clearedByCloud = clearTombstoneIds.has(id);
        if (clearedByCloud) {
            delete tombstones.assets[id];
        }

        // 3) 本地已移出（缓存淘汰、规范 ID 换绑或非删除过滤）：仅当另一标签页未对该条目做新修改时移出，绝不写墓碑。
        if (!local) {
            if (evictedIds.has(id) || base) {
                if (durable && (!base || deepEqual(durable, base))) {
                    remove(id);
                }
            }
            continue;
        }

        // 4) 本地存在且无字段变化（但若是云端权威回填且持久化缺失，仍需写入最新缓存）。
        if (base && deepEqual(base, local)) {
            if (clearedByCloud && !durable) {
                set(local);
            }
            continue;
        }

        // 5) 持久化尚无该条目：若非云端权威放行，则尊重其他标签页新写入的显式删除墓碑。
        if (!durable) {
            if (!clearedByCloud && (base || (tombstones.assets[id] ?? 0) > input.baseRevision)) continue;
            delete tombstones.assets[id];
            set(local);
            continue;
        }

        delete tombstones.assets[id];
        set(mergeEntity(base, local, durable));
    }

    return { state: { assets }, version: input.document.version, storageRevision: nextRevision, tombstones } satisfies AssetStorageDocument;
}

function readTombstones(raw: unknown): Record<string, number> {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
    return Object.fromEntries(Object.entries(raw).filter((entry): entry is [string, number] => typeof entry[1] === "number" && Number.isFinite(entry[1])));
}

function deepEqual(left: unknown, right: unknown) {
    if (Object.is(left, right)) return true;
    return JSON.stringify(left) === JSON.stringify(right);
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function mergeValue(base: unknown, local: unknown, durable: unknown): unknown {
    if (deepEqual(local, base)) return durable;
    if (deepEqual(durable, base)) return local;
    if (isRecord(base) && isRecord(local) && isRecord(durable)) return mergeRecord(base, local, durable);
    if (!isRecord(base) && isRecord(local) && isRecord(durable)) return mergeRecord({}, local, durable);
    return durable;
}

function mergeRecord(base: object, local: object, durable: object): Record<string, unknown> {
    const merged: Record<string, unknown> = {};
    for (const key of new Set([...Object.keys(base), ...Object.keys(local), ...Object.keys(durable)])) {
        const baseHas = Object.prototype.hasOwnProperty.call(base, key);
        const localHas = Object.prototype.hasOwnProperty.call(local, key);
        const durableHas = Object.prototype.hasOwnProperty.call(durable, key);
        const baseVal = Reflect.get(base, key);
        const localVal = Reflect.get(local, key);
        const durableVal = Reflect.get(durable, key);
        if (!localHas && baseHas) {
            if (durableHas && !deepEqual(durableVal, baseVal)) merged[key] = durableVal;
            continue;
        }
        if (!localHas) {
            if (durableHas) merged[key] = durableVal;
            continue;
        }
        if (!baseHas) {
            merged[key] = durableHas ? mergeValue(undefined, localVal, durableVal) : localVal;
            continue;
        }
        if (!durableHas) {
            if (!deepEqual(localVal, baseVal)) merged[key] = localVal;
            continue;
        }
        merged[key] = mergeValue(baseVal, localVal, durableVal);
    }
    return merged;
}

function mergeEntity<T extends object>(base: T | undefined, local: T, durable: T): T {
    const merged = mergeRecord(base ?? {}, local, durable);
    const result = Object.assign({}, durable);
    for (const key of Object.keys(result)) {
        if (!Object.prototype.hasOwnProperty.call(merged, key)) Reflect.deleteProperty(result, key);
    }
    for (const [key, value] of Object.entries(merged)) {
        Reflect.set(result, key, value);
    }
    return result;
}
