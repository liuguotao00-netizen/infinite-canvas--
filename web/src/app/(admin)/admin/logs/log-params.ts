import dayjs from "dayjs";

import type { AdminApiLogParams } from "@/services/api/admin";
import { normalizeLogView, type LogView } from "./log-view";

export const PAGE_SIZES = [20, 50, 100];

export const VIEW_OPTIONS: { value: LogView; label: string }[] = [
    { value: "troubleshoot", label: "排障" },
    { value: "billing", label: "计费" },
    { value: "all", label: "全部字段" },
];

export const RANGE_PRESETS = [
    { label: "近 7 天", value: 7 },
    { label: "近 30 天", value: 30 },
    { label: "近 90 天", value: 90 },
];

export type LogCapabilityFilter = "all" | "text" | "image" | "video" | "audio";
export type LogStatusFilter = "all" | "succeeded" | "failed";
export type LogRecordTypeFilter = "request" | "download" | "all";

export type LogSearchFilters = {
    view: LogView;
    keyword: string;
    status: LogStatusFilter;
    recordType: LogRecordTypeFilter;
    capability: LogCapabilityFilter;
    from: string;
    to: string;
    userId: string;
    model: string;
    channelId: string;
    smsScene: string;
    smsStatus: string;
    smsProvider: string;
    smsDate: string;
    page: number;
    pageSize: number;
};

export function readLogSearchFilters(params: URLSearchParams): LogSearchFilters {
    return {
        view: normalizeLogView(params.get("view")),
        keyword: params.get("filter") || "",
        status: normalizeStatus(params.get("status")),
        recordType: normalizeRecordType(params.get("recordType")),
        capability: normalizeCapability(params.get("capability")),
        from: normalizeDay(params.get("from")),
        to: normalizeDay(params.get("to")),
        userId: params.get("userId") || "",
        model: params.get("model") || "",
        channelId: params.get("channelId") || "",
        smsScene: params.get("smsScene") || "",
        smsStatus: params.get("smsStatus") || "",
        smsProvider: params.get("smsProvider") || "",
        smsDate: normalizeDay(params.get("date")),
        page: positiveInt(params.get("page"), 1),
        pageSize: normalizePageSize(params.get("pageSize")),
    };
}

export function toApiLogQuery(filters: LogSearchFilters): AdminApiLogParams {
    return {
        recordType: filters.recordType,
        capability: filters.capability === "all" ? undefined : filters.capability,
        keyword: filters.keyword || undefined,
        status: filters.status === "all" ? undefined : filters.status,
        userId: filters.userId || undefined,
        model: filters.model || undefined,
        channelId: filters.channelId || undefined,
        from: filters.from || undefined,
        to: filters.to || undefined,
        tz: browserTimeZone(),
    };
}

export function patchLogSearchParams(current: URLSearchParams, patch: Record<string, string | number>): URLSearchParams {
    const next = new URLSearchParams(current);
    Object.entries(patch).forEach(([key, value]) => {
        if (isDefaultSearchValue(key, value)) next.delete(key);
        else next.set(key, String(value));
    });
    return next;
}

function isDefaultSearchValue(key: string, value: string | number) {
    return (
        value === "" ||
        (key === "status" && value === "all") ||
        (key === "recordType" && value === "request") ||
        (key === "capability" && value === "all") ||
        (key === "page" && value === 1) ||
        (key === "pageSize" && value === 20)
    );
}

export function localDefaultRange() {
    return localRangePreset(30);
}

export function localRangePreset(days: number) {
    const today = dayjs().startOf("day");
    return { from: today.subtract(days - 1, "day").format("YYYY-MM-DD"), to: today.format("YYYY-MM-DD") };
}

export function browserTimeZone() {
    try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
    } catch {
        return "UTC";
    }
}

export function normalizeCapabilityLabel(value: string) {
    return { text: "文本", image: "图片", video: "视频", audio: "音频" }[value] || value;
}

export function formatLogDateTime(value: string) {
    if (!value) return "—";
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format("YYYY-MM-DD HH:mm:ss") : value;
}

function positiveInt(value: string | null, fallback: number) {
    const parsed = Number(value);
    return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}

function normalizePageSize(value: string | null) {
    const parsed = positiveInt(value, 20);
    return PAGE_SIZES.includes(parsed) ? parsed : 20;
}

function normalizeCapability(value: string | null): LogCapabilityFilter {
    return value === "text" || value === "image" || value === "video" || value === "audio" ? value : "all";
}

function normalizeStatus(value: string | null): LogStatusFilter {
    return value === "succeeded" || value === "failed" ? value : "all";
}

function normalizeRecordType(value: string | null): LogRecordTypeFilter {
    return value === "download" || value === "all" ? value : "request";
}

function normalizeDay(value: string | null) {
    if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return "";
    const parsed = dayjs(value);
    return parsed.isValid() && parsed.format("YYYY-MM-DD") === value ? value : "";
}
