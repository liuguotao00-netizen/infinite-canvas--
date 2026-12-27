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

export function rebaseAssetSnapshot(input: { document: AssetStorageDocument; baseAssets: Asset[]; localAssets: Asset[]; baseRevision: number }) {
    const nextRevision = input.document.storageRevision + 1;
    const tombstones = { assets: { ...input.document.tombstones.assets } };
    const baseById = new Map(input.baseAssets.map((asset) => [asset.id, asset]));
    const localById = new Map(input.localAssets.map((asset) => [asset.id, asset]));
    const durableById = new Map(input.document.state.assets.map((asset) => [asset.id, asset]));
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

    for (const id of new Set([...baseById.keys(), ...localById.keys()])) {
        const base = baseById.get(id);
        const local = localById.get(id);
        const durable = durableById.get(id);
        if (base && !local) {
            remove(id);
            tombstones.assets[id] = nextRevision;
            continue;
        }
        if (!local || (base && deepEqual(base, local))) continue;
        if (!durable) {
            if (base || (tombstones.assets[id] ?? 0) > input.baseRevision) continue;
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
