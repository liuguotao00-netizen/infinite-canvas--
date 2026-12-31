import type { AdminApiLogParams, AdminClientDiagnosticQuery } from "@/features/admin";
import { formatAdminCapabilityLabel } from "@/features/admin/lib/capability-labels";
import { browserTimeZone, formatDateTime, normalizeDateQueryParam, positiveIntQueryParam } from "@/features/admin/lib/query-params";
import { normalizeLogView, type LogView } from "./log-view";

export const PAGE_SIZES = [20, 50, 100];

export const VIEW_OPTIONS: { value: LogView; label: string }[] = [
    { value: "troubleshoot", label: "排障" },
    { value: "billing", label: "计费" },
    { value: "all", label: "全部字段" },
];

export const DIAGNOSTICS_VIEW_OPTION: { value: LogView; label: string } = {
    value: "diagnostics",
    label: "客户端诊断",
};

export const RANGE_PRESETS = [
    { label: "近 7 天", value: 7 },
    { label: "近 30 天", value: 30 },
    { label: "近 90 天", value: 90 },
];

type LogCapabilityFilter = "all" | "text" | "image" | "video" | "audio";
type LogStatusFilter = "all" | "succeeded" | "failed";
type LogRecordTypeFilter = "request" | "download" | "all";

export type LogSearchFilters = {
    view: LogView;
    keyword: string;
    status: LogStatusFilter;
    recordType: LogRecordTypeFilter;
    capability: LogCapabilityFilter;
    from: string;
    to: string;
    userId: string;
    projectId: string;
    fingerprint: string;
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
        projectId: params.get("projectId") || "",
        fingerprint: params.get("fingerprint") || "",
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

export function toClientDiagnosticQuery(filters: LogSearchFilters): AdminClientDiagnosticQuery {
    return {
        keyword: filters.keyword || undefined,
        userId: filters.userId || undefined,
        projectId: filters.projectId || undefined,
        fingerprint: filters.fingerprint || undefined,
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

export function normalizeCapabilityLabel(value: string) {
    return formatAdminCapabilityLabel(value, value);
}

export function formatLogDateTime(value: string) {
    return formatDateTime(value, "YYYY-MM-DD HH:mm:ss", "—");
}

function positiveInt(value: string | null, fallback: number) {
    return positiveIntQueryParam(value, fallback);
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
    return normalizeDateQueryParam(value);
}
