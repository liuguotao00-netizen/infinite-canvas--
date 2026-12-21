import { saveAs } from "file-saver";

import { assertSafeZipPath, assertZipEntrySize, createZip, readZip, readZipEntry } from "@/shared/lib/zip";
import PQueue from "p-queue";
import { getMediaBlob, setMediaBlob } from "@/shared/media/file-storage";
import { getImageBlob, setImageBlob } from "@/shared/media/image-storage";
import type { Asset } from "@/features/asset-state";

type AssetExportFile = {
    app: "mfncanvas";
    version: 1;
    exportedAt: string;
    assets: Asset[];
    files: AssetExportItem[];
};

type AssetExportItem = {
    storageKey: string;
    path: string;
    mimeType: string;
    bytes: number;
};

export async function exportAssets(assets: Asset[]) {
    const files: AssetExportItem[] = [];
    const zipFiles: { name: string; data: BlobPart }[] = [];
    const queue = new PQueue({ concurrency: 4 });

    await Promise.all(
        assets.map((asset) =>
            queue.add(async () => {
                if (asset.kind !== "image" && asset.kind !== "video" && asset.kind !== "audio") return;
                const storageKey = asset.data.storageKey;
                if (!storageKey) return;
                const blob = asset.kind === "image" ? await getImageBlob(storageKey) : await getMediaBlob(storageKey);
                if (!blob) return;
                const path = `files/${safeFileName(storageKey)}.${fileExtension(blob.type, asset.kind)}`;
                files.push({ storageKey, path, mimeType: blob.type || asset.data.mimeType, bytes: blob.size });
                zipFiles.push({ name: path, data: blob });
            }),
        ),
    );

    const data: AssetExportFile = { app: "mfncanvas", version: 1, exportedAt: new Date().toISOString(), assets, files };
    const zip = await createZip([{ name: "assets.json", data: JSON.stringify(data, null, 2) }, ...zipFiles]);
    saveAs(zip, "我的素材.zip");
}

const ASSET_PACKAGE_APP = "mfncanvas";
const ASSET_PACKAGE_VERSION = 1;
const STORAGE_KEY_PATTERN = /^[a-zA-Z0-9_-]+:[^:\s]+:[^:\s]+$/;

export function validateAssetPackage(data: unknown): AssetExportFile {
    if (!data || typeof data !== "object" || Array.isArray(data)) throw new Error("素材包格式无效");
    const record = data as Record<string, unknown>;
    if (record.app !== ASSET_PACKAGE_APP || record.version !== ASSET_PACKAGE_VERSION) throw new Error("素材包版本不受支持");
    if (!Array.isArray(record.assets) || !Array.isArray(record.files)) throw new Error("素材包内容缺失");
    if (!record.assets.every((asset) => asset && typeof asset === "object" && !Array.isArray(asset))) throw new Error("素材记录无效");
    const seenKeys = new Set<string>();
    const seenPaths = new Set<string>();
    const files = record.files.map((raw): AssetExportItem => {
        if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error("素材文件记录无效");
        const item = raw as Record<string, unknown>;
        if (typeof item.storageKey !== "string" || !STORAGE_KEY_PATTERN.test(item.storageKey)) throw new Error("素材存储键无效");
        if (typeof item.path !== "string" || !item.path.startsWith("files/")) throw new Error("素材文件路径无效");
        assertSafeZipPath(item.path);
        if (typeof item.mimeType !== "string" || !/^[a-z0-9.+-]+\/[a-z0-9.+-]+$/i.test(item.mimeType)) throw new Error("素材类型无效");
        if (typeof item.bytes !== "number" || !Number.isFinite(item.bytes) || item.bytes < 0) throw new Error("素材体积无效");
        if (seenKeys.has(item.storageKey) || seenPaths.has(item.path)) throw new Error("素材包包含重复资源");
        seenKeys.add(item.storageKey);
        seenPaths.add(item.path);
        return { storageKey: item.storageKey, path: item.path, mimeType: item.mimeType, bytes: item.bytes };
    });
    return {
        app: ASSET_PACKAGE_APP,
        version: ASSET_PACKAGE_VERSION,
        exportedAt: typeof record.exportedAt === "string" ? record.exportedAt : "",
        assets: record.assets as Asset[],
        files,
    };
}

export async function readAssetPackage(file: File) {
    const zip = await readZip(file);
    const assetFile = zip.get("assets.json");
    if (!assetFile) throw new Error("missing assets.json");
    const data = validateAssetPackage(JSON.parse(await assetFile.text()));
    const queue = new PQueue({ concurrency: 4 });
    await Promise.all(
        data.files.map((item) =>
            queue.add(async () => {
                const blob = readZipEntry(zip, item.path);
                assertZipEntrySize(item.path, item.bytes, blob);
                const typedBlob = blob.type ? blob : blob.slice(0, blob.size, item.mimeType);
                await (item.storageKey.startsWith("image:") ? setImageBlob(item.storageKey, typedBlob) : setMediaBlob(item.storageKey, typedBlob));
            }),
        ),
    );
    return data.assets;
}

function safeFileName(value: string) {
    return value.replace(/[\\/:*?"<>|]/g, "_");
}

function fileExtension(mimeType: string, kind: Asset["kind"]) {
    if (mimeType.includes("png")) return "png";
    if (mimeType.includes("jpeg")) return "jpg";
    if (mimeType.includes("webp")) return "webp";
    if (mimeType.includes("gif")) return "gif";
    if (mimeType.includes("mp4")) return "mp4";
    if (mimeType.includes("webm")) return "webm";
    if (mimeType.includes("mpeg")) return "mp3";
    if (mimeType.includes("wav")) return "wav";
    return kind === "image" ? "png" : "bin";
}
