













import { workbenchLogRuntimeStatus } from "@/shared/lib/generation-task-status";
import { parseGenerationTimestamp } from "@/shared/lib/generation-history-core";
import type { GeneratedVideo, GenerationLog } from "./video-workbench-types";


/** 视频历史后台请求/媒体 URL 解析：读取当前统一任务输入中的字符串与对象字段。 */
export function parseJsonRecord(value?: string): Record<string, unknown> {
    if (!value) return {};
    try {
        const parsed = JSON.parse(value);
        return parseRecord(parsed) || {};
    } catch {
        return {};
    }
}

export function parseRecord(value: unknown) {
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

export function fieldString(value: unknown) {
    if (typeof value === "string") return value.trim();
    if (typeof value === "number" || typeof value === "boolean") return String(value);
    if (Array.isArray(value)) return fieldString(value[0]);
    return "";
}

export function parseTaskTimestamp(value: unknown) {
    return parseGenerationTimestamp(value);
}

export function videoLogRejectsDurableSuccess(log: { status?: GenerationLog["status"]; video?: GeneratedVideo }) {
    if (workbenchLogRuntimeStatus(log.status) !== "success" || !log.video) return false;
    const url = log.video.url?.trim() || "";
    const key = log.video.storageKey?.trim() || "";
    if (key.startsWith("file:") || key.startsWith("resource:")) return false;
    if (url.startsWith("data:")) return true;
    if (!key && url.startsWith("blob:")) return true;
    return false;
}
