import localforage from "localforage";

import { createScopedLocalforageStore } from "@/lib/scoped-localforage";

/** 从 localForage 生图/生视频日志里收集仍被引用的 storageKey（仅当前账号 scope）。 */
export async function collectGenerationLogStorageKeys(target: Set<string>) {
    try {
        const imageLogStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "image_generation_logs" }));
        await imageLogStore.iterate((log: unknown) => {
            appendLogStorageKeys(log, target);
        });
        const videoLogStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "video_generation_logs" }));
        await videoLogStore.iterate((log: unknown) => {
            appendLogStorageKeys(log, target);
        });
    } catch (error) {
        console.error("Error iterating generation logs for storage keys", error);
    }
}

export async function listGenerationLogStorageKeys(): Promise<string[]> {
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
