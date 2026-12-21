import type { AdminStorageObject, AdminStorageStats } from "@/features/admin";

/** 存储资源管理页选项与展示格式化工具，纯函数便于单测。 */
export const kindOptions = [
    { value: "all", label: "全部类型" },
    { value: "image", label: "图片" },
    { value: "video", label: "视频" },
    { value: "audio", label: "音频" },
    { value: "file", label: "文件" },
];

export const statusOptions = [
    { value: "all", label: "全部状态" },
    { value: "pending", label: "待处理" },
    { value: "ready", label: "已就绪" },
    { value: "failed", label: "失败" },
    { value: "deleted", label: "已删除" },
];

export const providerOptions = [
    { value: "all", label: "全部存储" },
    { value: "local", label: "本地" },
    { value: "aliyun", label: "阿里云 OSS" },
    { value: "tencent", label: "腾讯云 COS" },
    { value: "qiniu", label: "七牛云 Kodo" },
    { value: "volcengine", label: "火山引擎 TOS" },
    { value: "s3", label: "S3" },
];

export const optionValues = {
    kind: kindOptions.map((item) => item.value),
    status: statusOptions.map((item) => item.value),
    provider: providerOptions.map((item) => item.value),
};

export function normalizeOption(value: string | null, values: string[]) {
    return value && values.includes(value) ? value : "all";
}

export function positiveInt(value: string | null, fallback: number) {
    const parsed = Number(value);
    return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}

export function normalizePageSize(value: string | null) {
    const parsed = positiveInt(value, 20);
    return [20, 50, 100].includes(parsed) ? parsed : 20;
}

export function fileName(objectKey?: string) {
    return (objectKey || "").split("/").filter(Boolean).at(-1) || "";
}

export function kindLabel(kind?: string) {
    return ({ image: "图片", video: "视频", audio: "音频", file: "文件" } as Record<string, string>)[kind || ""] || kind || "未知";
}

export function statusLabel(status?: string) {
    const value = status || "ready";
    return ({ pending: "待处理", ready: "已就绪", failed: "失败", deleted: "已删除" } as Record<string, string>)[value] || value;
}

export function statusColor(status?: string) {
    const value = status || "ready";
    if (value === "ready") return "green";
    if (value === "pending") return "gold";
    if (value === "failed") return "red";
    return "default";
}

export function providerLabel(provider?: string) {
    return ({ local: "本地", aliyun: "阿里云 OSS", tencent: "腾讯云 COS", qiniu: "七牛云 Kodo", volcengine: "火山引擎 TOS", s3: "S3" } as Record<string, string>)[provider || ""] || provider || "本地";
}

export function isReady(item: AdminStorageObject) {
    return (item.status || "ready") === "ready";
}

export function resourceFileUrl(item: AdminStorageObject, download = false) {
    const base = item.id ? `/api/resources/${encodeURIComponent(item.id)}/file` : item.fileUrl || "";
    if (!base || !download) return base;
    return base.includes("?") ? `${base}&download=1` : `${base}?download=1`;
}

export function resourceSpec(item: AdminStorageObject) {
    const width = item.width || 0;
    const height = item.height || 0;
    if (width > 0 && height > 0) return `${width} × ${height}`;
    const duration = item.durationMs || 0;
    if (duration > 0) {
        const seconds = Math.round(duration / 1000);
        const minutes = Math.floor(seconds / 60);
        return minutes > 0 ? `${minutes}:${String(seconds % 60).padStart(2, "0")}` : `${seconds} 秒`;
    }
    return "--";
}


export function providerBytes(stats: AdminStorageStats | null) {
    if (stats?.localBytes != null || stats?.remoteBytes != null) {
        return { local: stats.localBytes || 0, remote: stats.remoteBytes || 0 };
    }
    let local = 0;
    let remote = 0;
    for (const row of stats?.byProvider || []) {
        const key = (row.key || "").toLowerCase();
        if (!key || key === "local") local += row.bytes || 0;
        else remote += row.bytes || 0;
    }
    return { local, remote };
}
