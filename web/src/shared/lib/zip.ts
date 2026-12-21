import { unzipSync, zipSync } from "fflate";
import PQueue from "p-queue";

type ZipFile = {
    name: string;
    data: BlobPart;
};

type ZipLimits = {
    maxEntries: number;
    maxEntryBytes: number;
    maxTotalBytes: number;
    maxFileBytes: number;
    concurrency: number;
};

/** 大 ZIP 导入/导出资源上限：限制条目数、单条目/总大小与并发读取。 */
const DEFAULT_ZIP_LIMITS: ZipLimits = {
    maxEntries: 500,
    maxEntryBytes: 128 * 1024 * 1024,
    maxTotalBytes: 512 * 1024 * 1024,
    maxFileBytes: 512 * 1024 * 1024,
    concurrency: 4,
};

function resolveLimits(limits?: Partial<ZipLimits>): ZipLimits {
    return { ...DEFAULT_ZIP_LIMITS, ...(limits || {}) };
}

export async function createZip(files: ZipFile[], limitsInput?: Partial<ZipLimits>) {
    const limits = resolveLimits(limitsInput);
    if (files.length > limits.maxEntries) throw new Error(`压缩包条目数超过上限（${limits.maxEntries}）`);
    let totalBytes = 0;
    for (const file of files) {
        assertSafeZipPath(file.name);
        totalBytes += new Blob([file.data]).size;
    }
    if (totalBytes > limits.maxTotalBytes) throw new Error(`压缩包总大小超过上限（${Math.round(limits.maxTotalBytes / 1024 / 1024)} MB）`);
    const queue = new PQueue({ concurrency: limits.concurrency });
    const entries = await Promise.all(
        files.map((file) =>
            queue.add(async () => {
                const data = new Uint8Array(await new Blob([file.data]).arrayBuffer());
                if (data.byteLength > limits.maxEntryBytes) throw new Error(`压缩包单文件超过上限：${file.name}`);
                return [file.name, data] as const;
            }),
        ),
    );
    return new Blob([zipSync(Object.fromEntries(entries), { level: 0 })], { type: "application/zip" });
}

export async function readZip(file: Blob, limitsInput?: Partial<ZipLimits>) {
    const limits = resolveLimits(limitsInput);
    if (file.size > limits.maxFileBytes) throw new Error(`压缩包文件过大（上限 ${Math.round(limits.maxFileBytes / 1024 / 1024)} MB）`);
    const buffer = new Uint8Array(await file.arrayBuffer());
    if (buffer.byteLength > limits.maxFileBytes) throw new Error(`压缩包文件过大（上限 ${Math.round(limits.maxFileBytes / 1024 / 1024)} MB）`);
    let entryCount = 0;
    let totalBytes = 0;
    const entries = unzipSync(buffer, {
        filter(entry) {
            assertSafeZipPath(entry.name);
            entryCount += 1;
            totalBytes += entry.originalSize;
            if (entryCount > limits.maxEntries) throw new Error(`压缩包条目数超过上限（${limits.maxEntries}）`);
            if (entry.originalSize > limits.maxEntryBytes) throw new Error(`压缩包单文件超过上限：${entry.name}`);
            if (totalBytes > limits.maxTotalBytes) throw new Error(`压缩包解压总大小超过上限（${Math.round(limits.maxTotalBytes / 1024 / 1024)} MB）`);
            return true;
        },
    });
    return new Map(Object.entries(entries).map(([name, data]) => [name, new Blob([data])]));
}

/** 拒绝绝对路径/反斜杠/空段/父目录段，防止 ZIP 导入写越界路径。 */
export function assertSafeZipPath(path: string) {
    if (!path || path.startsWith("/") || path.includes("\\")) throw new Error("压缩包路径无效");
    const segments = path.split("/");
    if (segments.some((segment) => segment === "" || segment === "." || segment === "..")) throw new Error("压缩包路径无效");
}

/** 读取必需条目：缺失资源直接拒绝导入，避免半包静默跳过。 */
export function readZipEntry(zip: Map<string, Blob>, path: string) {
    assertSafeZipPath(path);
    const blob = zip.get(path);
    if (!blob) throw new Error(`压缩包缺少资源：${path}`);
    return blob;
}

/** 校验 ZIP 条目实际体积与清单声明一致，拒绝被截断或篡改的资源。 */
export function assertZipEntrySize(path: string, expectedBytes: number, blob: Blob) {
    if (!Number.isFinite(expectedBytes) || expectedBytes < 0 || blob.size !== expectedBytes) {
        throw new Error(`压缩包资源大小不一致：${path}`);
    }
}
