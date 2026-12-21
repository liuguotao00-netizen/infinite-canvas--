import { saveAs } from "file-saver";
import PQueue from "p-queue";

import { assertSafeZipPath, createZip } from "@/shared/lib/zip";
import { getMediaBlob } from "@/shared/media/file-storage";
import { getImageBlob } from "@/shared/media/image-storage";
import type { CanvasExportAsset, CanvasExportFile } from "../export-types";
import type { CanvasProject } from "@/features/canvas";

const CANVAS_PACKAGE_APP = "mfncanvas";
const CANVAS_PACKAGE_VERSION = 3;
const STORAGE_KEY_PATTERN = /^[a-zA-Z0-9_-]+:[^:\s]+:[^:\s]+$/;

/** 画布压缩包强校验：仅接受当前版本（v3），资源路径/存储键/项目结构非法或含旧 metadata 字段直接拒绝。 */
export function parseCanvasExportFile(data: unknown): CanvasExportFile {
    if (!data || typeof data !== "object" || Array.isArray(data)) throw new Error("画布包格式无效");
    const record = data as Record<string, unknown>;
    if (record.app !== CANVAS_PACKAGE_APP || record.version !== CANVAS_PACKAGE_VERSION) throw new Error("画布包版本不受支持");
    if (!Array.isArray(record.projects)) throw new Error("画布包缺少项目列表");
    const seenProjectIds = new Set<string>();
    const seenStorageKeys = new Set<string>();
    const seenPaths = new Set<string>();
    const projects = record.projects.map((raw): CanvasExportFile["projects"][number] => {
        if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error("画布项目记录无效");
        const item = raw as Record<string, unknown>;
        const project = item.project;
        if (!project || typeof project !== "object" || Array.isArray(project)) throw new Error("画布项目数据无效");
        const projectRecord = project as Record<string, unknown>;
        if (typeof projectRecord.id !== "string" || !projectRecord.id.trim()) throw new Error("画布项目 ID 无效");
        if (seenProjectIds.has(projectRecord.id)) throw new Error("画布包包含重复项目");
        seenProjectIds.add(projectRecord.id);
        if (typeof projectRecord.title !== "string" || !Array.isArray(projectRecord.nodes) || !Array.isArray(projectRecord.connections) || !Array.isArray(projectRecord.chatSessions)) {
            throw new Error("画布项目结构无效");
        }
        if (!Array.isArray(item.files)) throw new Error("画布项目资源清单无效");
        const prefix = `projects/${projectRecord.id}/files/`;
        const files = item.files.map((rawFile): CanvasExportAsset => {
            if (!rawFile || typeof rawFile !== "object" || Array.isArray(rawFile)) throw new Error("画布资源记录无效");
            const file = rawFile as Record<string, unknown>;
            if (typeof file.storageKey !== "string" || !STORAGE_KEY_PATTERN.test(file.storageKey)) throw new Error("画布资源存储键无效");
            if (typeof file.path !== "string" || !file.path.startsWith(prefix)) throw new Error("画布资源路径无效");
            assertSafeZipPath(file.path);
            if (typeof file.mimeType !== "string" || !/^[a-z0-9.+-]+\/[a-z0-9.+-]+$/i.test(file.mimeType)) throw new Error("画布资源类型无效");
            if (typeof file.bytes !== "number" || !Number.isFinite(file.bytes) || file.bytes < 0) throw new Error("画布资源体积无效");
            if (seenStorageKeys.has(file.storageKey) || seenPaths.has(file.path)) throw new Error("画布包包含重复资源");
            seenStorageKeys.add(file.storageKey);
            seenPaths.add(file.path);
            return { storageKey: file.storageKey, path: file.path, mimeType: file.mimeType, bytes: file.bytes };
        });
        return { project: project as CanvasProject, files };
    });
    return {
        app: CANVAS_PACKAGE_APP,
        version: CANVAS_PACKAGE_VERSION,
        exportedAt: typeof record.exportedAt === "string" ? record.exportedAt : "",
        projects,
    };
}

export async function exportCanvasProjects(projects: CanvasProject[], fileName = "没烦恼创作") {
    const zipFiles: { name: string; data: BlobPart }[] = [];
    const queue = new PQueue({ concurrency: 4 });
    const exportedProjects = await Promise.all(
        projects.map(async (project) => {
            const files: CanvasExportAsset[] = [];
            await Promise.all(
                collectStorageKeys(project).map((storageKey) =>
                    queue.add(async () => {
                        const blob = storageKey.startsWith("image:") ? await getImageBlob(storageKey) : await getMediaBlob(storageKey);
                        if (!blob) return;
                        const path = `projects/${project.id}/files/${safeFileName(storageKey)}.${fileExtension(blob.type, storageKey)}`;
                        files.push({ storageKey, path, mimeType: blob.type || "application/octet-stream", bytes: blob.size });
                        zipFiles.push({ name: path, data: blob });
                    }),
                ),
            );
            return { project, files };
        }),
    );

    const data: CanvasExportFile = { app: "mfncanvas", version: 3, exportedAt: new Date().toISOString(), projects: exportedProjects };
    const zip = await createZip([{ name: "projects.json", data: JSON.stringify(data, null, 2) }, ...zipFiles]);
    saveAs(zip, `${safeFileName(fileName)}.zip`);
}

function collectStorageKeys(value: unknown, keys = new Set<string>()) {
    if (!value || typeof value !== "object") return [...keys];
    if ("storageKey" in value && typeof value.storageKey === "string" && value.storageKey.includes(":")) keys.add(value.storageKey);
    Object.values(value).forEach((item) => (Array.isArray(item) ? item.forEach((child) => collectStorageKeys(child, keys)) : collectStorageKeys(item, keys)));
    return [...keys];
}

function safeFileName(value: string) {
    return value.replace(/[\\/:*?"<>|]/g, "_");
}

function fileExtension(mimeType: string, storageKey: string) {
    if (mimeType.includes("png")) return "png";
    if (mimeType.includes("jpeg")) return "jpg";
    if (mimeType.includes("webp")) return "webp";
    if (mimeType.includes("gif")) return "gif";
    if (mimeType.includes("mp4")) return "mp4";
    if (mimeType.includes("webm")) return "webm";
    return storageKey.startsWith("image:") ? "png" : "bin";
}
