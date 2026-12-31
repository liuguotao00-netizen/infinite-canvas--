import { saveAs } from "file-saver";
import PQueue from "p-queue";

import { getResourceBlob, isResourceUrl, resourceIdFromStorageKey, resourceIdFromUrl } from "@/shared/api/resources";
import { createZip } from "@/shared/lib/zip";
import { getMediaBlob } from "@/shared/media/file-storage";
import { getImageBlob } from "@/shared/media/image-storage";
import { isLocalMediaStorageKey } from "@/shared/media/media-store";
import { loadCanvasDrawing, serializeCanvasDrawingSnapshot } from "@/features/canvas/lib/canvas-drawing-storage";
import { parseCanvasExportFile, STORAGE_KEY_PATTERN } from "@/features/canvas/services/canvas-zip-import";
import type { CanvasExportAsset, CanvasExportFile } from "../export-types";
import type { CanvasProject } from "@/features/canvas";

export { parseCanvasExportFile };

type CanvasExportMissingResource = {
    projectId: string;
    storageKey: string;
    reason: string;
};

/** 优先读取本地/缓存 Blob；若为云端 `resource:<id>` 且缓存未命中或读取异常，显式回退直调 `getResourceBlob`。 */
async function loadExportableBlob(storageKey: string): Promise<Blob | null> {
    let blob: Blob | null = null;
    let cacheError: unknown = null;
    try {
        blob = storageKey.startsWith("image:") ? await getImageBlob(storageKey) : await getMediaBlob(storageKey);
    } catch (error) {
        cacheError = error;
    }
    if (blob) return blob;
    if (resourceIdFromStorageKey(storageKey)) {
        return await getResourceBlob(storageKey);
    }
    if (cacheError) throw cacheError;
    return null;
}

export async function exportCanvasProjects(projects: CanvasProject[], fileName = "没烦恼创作") {
    const zipFiles: { name: string; data: BlobPart }[] = [];
    const missingResources: CanvasExportMissingResource[] = [];
    const queue = new PQueue({ concurrency: 4 });
    const exportedProjects = await Promise.all(
        projects.map(async (rawProject) => {
            const project = structuredClone(rawProject);
            const files: CanvasExportAsset[] = [];
            const usedPaths = new Set<string>();
            const inlineDrawingBlobs = new Map<string, Blob>();

            // 离线涂鸦节点若尚无云端 drawingStorageKey，主动读取本地 IDB 矢量快照打包进 ZIP，保障跨端无损导入。
            for (const node of project.nodes || []) {
                const drawingId = node.metadata?.drawingId?.trim();
                const existingKey = node.metadata?.drawingStorageKey?.trim();
                if (!drawingId || existingKey) continue;
                const localDrawing = await loadCanvasDrawing(project.id, drawingId).catch(() => null);
                if (!localDrawing?.snapshot) continue;
                const syntheticKey = `file:export-drawing:${drawingId}`;
                node.metadata = { ...node.metadata, drawingStorageKey: syntheticKey };
                inlineDrawingBlobs.set(
                    syntheticKey,
                    new Blob([serializeCanvasDrawingSnapshot(localDrawing.snapshot)], { type: "application/json" }),
                );
            }

            await Promise.all(
                collectStorageKeys(project).map((storageKey) =>
                    queue.add(async () => {
                        let blob: Blob | null = inlineDrawingBlobs.get(storageKey) ?? null;
                        let reason = "资源不存在或未缓存";
                        if (!blob) {
                            try {
                                blob = await loadExportableBlob(storageKey);
                            } catch (error) {
                                reason = error instanceof Error && error.message.trim() ? error.message.trim() : "资源拉取失败";
                            }
                        }
                        if (!blob) {
                            missingResources.push({ projectId: project.id, storageKey, reason });
                            return;
                        }
                        const ext = fileExtension(blob.type, storageKey);
                        const baseName = safeFileName(storageKey);
                        let path = `projects/${project.id}/files/${baseName}.${ext}`;
                        let suffix = 2;
                        while (usedPaths.has(path)) {
                            path = `projects/${project.id}/files/${baseName}_${suffix}.${ext}`;
                            suffix += 1;
                        }
                        usedPaths.add(path);
                        files.push({ storageKey, path, mimeType: blob.type || "application/octet-stream", bytes: blob.size });
                        zipFiles.push({ name: path, data: blob });
                    }),
                ),
            );
            return { project, files };
        }),
    );

    if (missingResources.length > 0) {
        const first = missingResources[0]!;
        const detail =
            missingResources.length === 1
                ? `资源 ${first.storageKey} 拉取失败（${first.reason}）`
                : `共 ${missingResources.length} 个资源拉取失败（例如 ${first.storageKey}：${first.reason}）`;
        throw new Error(`导出中止，${detail}，未生成不完整压缩包`);
    }

    const data: CanvasExportFile = { app: "mfncanvas", version: 3, exportedAt: new Date().toISOString(), projects: exportedProjects };
    const zip = await createZip([{ name: "projects.json", data: JSON.stringify(data, null, 2) }, ...zipFiles]);
    saveAs(zip, `${safeFileName(fileName)}.zip`);
}

function collectBareStorageKey(raw: unknown, keys: Set<string>) {
    if (typeof raw !== "string") return;
    const trimmed = raw.trim();
    if (!trimmed) return;
    // 裸字符串仅收集合法云端 resource:<id> 与本地媒体存储键，避免误抓带端口的 http(s) 或 blob URL。
    if (STORAGE_KEY_PATTERN.test(trimmed) && (trimmed.startsWith("resource:") || isLocalMediaStorageKey(trimmed))) {
        keys.add(trimmed);
        return;
    }
    if (isResourceUrl(trimmed)) {
        const resourceId = resourceIdFromUrl(trimmed);
        const resourceKey = resourceId ? `resource:${resourceId}` : "";
        if (resourceKey && STORAGE_KEY_PATTERN.test(resourceKey)) keys.add(resourceKey);
    }
}

function collectStorageKeys(value: unknown, keys = new Set<string>()) {
    if (!value || typeof value !== "object") return [...keys];
    const record = value as Record<string, unknown>;
    if (typeof record.storageKey === "string") {
        const trimmed = record.storageKey.trim();
        if (STORAGE_KEY_PATTERN.test(trimmed)) keys.add(trimmed);
    }
    for (const bareField of ["mask", "voiceSampleResourceKey", "voiceSampleUrl", "drawingStorageKey", "previewUrl"] as const) {
        if (typeof record[bareField] === "string") {
            collectBareStorageKey(record[bareField], keys);
        }
    }
    if (Array.isArray(record.references)) {
        record.references.forEach((entry) => collectBareStorageKey(entry, keys));
    }
    Object.values(record).forEach((item) => (Array.isArray(item) ? item.forEach((child) => collectStorageKeys(child, keys)) : collectStorageKeys(item, keys)));
    return [...keys];
}

function safeFileName(value: string) {
    return value.replace(/[\\/:*?"<>|]/g, "_");
}

function fileExtension(mimeType: string, storageKey: string) {
    const normalized = mimeType.toLowerCase();
    if (normalized.includes("json")) return "json";
    if (normalized.includes("png")) return "png";
    if (normalized.includes("jpeg") || normalized.includes("jpg")) return "jpg";
    if (normalized.includes("webp")) return "webp";
    if (normalized.includes("gif")) return "gif";
    if (normalized.includes("audio/mpeg") || normalized.includes("audio/mp3")) return "mp3";
    if (normalized.includes("audio/wav") || normalized.includes("audio/x-wav") || normalized.includes("audio/wave")) return "wav";
    if (normalized.includes("audio/ogg")) return "ogg";
    if (normalized.includes("audio/mp4") || normalized.includes("audio/x-m4a") || normalized.includes("audio/m4a")) return "m4a";
    if (normalized.includes("audio/webm")) return "webm";
    if (normalized.includes("mp4")) return "mp4";
    if (normalized.includes("webm")) return "webm";
    return storageKey.startsWith("image:") ? "png" : "bin";
}
