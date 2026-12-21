"use client";

import { createIdbStore } from "@/shared/lib/idb-store";
import { createScopedIdbStore } from "@/shared/lib/scoped-idb-store";

/** 生成历史相关 IndexedDB store 的唯一打开入口（按账号 scope 隔离）。 */
export const IMAGE_CATEGORY_STORE_KEY = "mfncanvas:image_generation_categories";


export const imageLogStore = createScopedIdbStore(createIdbStore("mfncanvas", "image_generation_logs"));
export const imageCategoryStore = createScopedIdbStore(createIdbStore("mfncanvas", "image_generation_categories"));
export const videoLogStore = createScopedIdbStore(createIdbStore("mfncanvas", "video_generation_logs"));

export async function readScopedValues<T>(store: ReturnType<typeof createScopedIdbStore>): Promise<T[]> {
    const values: T[] = [];
    await store.iterate<T, void>((value) => {
        values.push(value);
    });
    return values;
}





/** 从生图/生视频历史收集仍被引用的 storageKey（仅当前账号 scope）。 */
export async function collectGenerationLogStorageKeys(target: Set<string>) {
    for (const store of [imageLogStore, videoLogStore]) {
        await readScopedValues<unknown>(store).then((logs) => logs.forEach((log) => appendLogStorageKeys(log, target)));
    }
}

export async function listGenerationLogStorageKeys() {
    const keys = new Set<string>();
    await collectGenerationLogStorageKeys(keys);
    return [...keys];
}

function appendLogStorageKeys(log: unknown, target: Set<string>) {
    if (!log || typeof log !== "object") return;
    const record = log as Record<string, unknown>;
    const images = record.images;
    if (Array.isArray(images)) {
        for (const img of images) {
            const key = (img as { storageKey?: string } | null)?.storageKey;
            if (key) target.add(key);
        }
    }
    const references = record.references;
    if (Array.isArray(references)) {
        for (const ref of references) {
            const key = (ref as { storageKey?: string } | null)?.storageKey;
            if (key) target.add(key);
        }
    }
    const video = record.video as { storageKey?: string } | undefined;
    if (video?.storageKey) target.add(video.storageKey);
}
