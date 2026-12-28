import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { queryErrorMessage } from "@/shared/api/client";
import { adminSettingsQueryKeys, fetchAdminClientDiagnostics, fetchAdminSmsLogs, fetchAdminUsers, listAdminAllChannelModels, listAdminApiLogs, listAdminChannels, type AdminClientDiagnosticSummary, type AdminSmsLog, type ApiCallLog } from "@/features/admin";
import { toApiLogQuery, toClientDiagnosticQuery, type LogSearchFilters } from "./log-params";

type SelectOption = { value: string; label: string };

/** 日志筛选下拉的基础数据：用户、渠道与模型（远程搜索 + TanStack Query 取消过期请求）。 */
export function useLogFilterOptions(token: string | null) {
    const [userKeyword, setUserKeyword] = useState("");
    const [debouncedUserKeyword, setDebouncedUserKeyword] = useState("");
    const [modelKeyword, setModelKeyword] = useState("");
    const [debouncedModelKeyword, setDebouncedModelKeyword] = useState("");

    useEffect(() => {
        const handle = window.setTimeout(() => setDebouncedUserKeyword(userKeyword.trim()), 250);
        return () => window.clearTimeout(handle);
    }, [userKeyword]);

    useEffect(() => {
        const handle = window.setTimeout(() => setDebouncedModelKeyword(modelKeyword.trim()), 250);
        return () => window.clearTimeout(handle);
    }, [modelKeyword]);

    const usersQuery = useQuery({
        queryKey: ["admin", "log-filter-users", token, debouncedUserKeyword],
        queryFn: ({ signal }) => fetchAdminUsers({ keyword: debouncedUserKeyword || undefined, page: 1, pageSize: 20 }, signal),
        enabled: Boolean(token),
    });

    const modelsQuery = useQuery({
        queryKey: ["admin", "log-filter-models", token, debouncedModelKeyword],
        queryFn: ({ signal }) => listAdminAllChannelModels({ q: debouncedModelKeyword || undefined }, signal),
        enabled: Boolean(token),
    });

    const settingsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.channels(token || ""),
        queryFn: ({ signal }) => listAdminChannels(signal),
        enabled: Boolean(token),
    });

    const userOptions: SelectOption[] = (usersQuery.data?.items || []).map((user) => ({ value: user.id, label: user.username || user.id }));
    const channelOptions: SelectOption[] = (settingsQuery.data?.channels || []).map((channel) => ({ value: channel.id, label: channel.name || channel.id }));
    const modelOptions = Array.from(new Set((modelsQuery.data?.models || []).map((item) => item.modelKey).filter(Boolean))).sort();

    return {
        userOptions,
        searchUserOptions: (keyword: string) => setUserKeyword(keyword),
        channelOptions,
        modelOptions,
        searchModelOptions: (keyword: string) => setModelKeyword(keyword),
    };
}

/** 请求明细列表：按 URL 筛选条件拉取，返回加载态与刷新入口。 */
export function useApiLogData(token: string | null, filters: LogSearchFilters, enabled: boolean) {
    const queryClient = useQueryClient();
    const queryKey = [
        "admin",
        "api-logs",
        token,
        enabled,
        filters.keyword,
        filters.status,
        filters.recordType,
        filters.capability,
        filters.from,
        filters.to,
        filters.userId,
        filters.model,
        filters.channelId,
        filters.page,
        filters.pageSize,
    ] as const;

    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) => listAdminApiLogs({ ...toApiLogQuery(filters), page: filters.page, pageSize: filters.pageSize }, signal),
        enabled: Boolean(token && enabled),
    });

    const logs = query.data?.logs || [];
    const total = query.data?.total || 0;
    const error = query.isError ? queryErrorMessage(query.error, "读取请求明细失败") : "";

    const setLogs = (updater: (items: ApiCallLog[]) => ApiCallLog[]) => {
        queryClient.setQueryData<{ logs: ApiCallLog[]; total: number }>(queryKey, (previous) =>
            previous ? { ...previous, logs: updater(previous.logs || []) } : previous,
        );
    };

    return { logs, setLogs, total, loading: query.isFetching, error, refresh: () => void query.refetch() };
}

/** 短信记录列表：与请求明细共享分页和关键字，按短信专属筛选拉取。 */
export function useSmsLogData(token: string | null, filters: LogSearchFilters, enabled: boolean) {
    const queryKey = [
        "admin",
        "sms-logs",
        token,
        enabled,
        filters.keyword,
        filters.smsScene,
        filters.smsStatus,
        filters.smsProvider,
        filters.smsDate,
        filters.page,
        filters.pageSize,
    ] as const;

    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) =>
            fetchAdminSmsLogs(
                {
                    page: filters.page,
                    pageSize: filters.pageSize,
                    keyword: filters.keyword || undefined,
                    scene: filters.smsScene || undefined,
                    status: filters.smsStatus || undefined,
                    provider: filters.smsProvider || undefined,
                    date: filters.smsDate || undefined,
                },
                signal,
            ),
        enabled: Boolean(token && enabled),
    });

    const logs: AdminSmsLog[] = query.data?.items || [];
    const total = query.data?.total || 0;
    const error = query.isError ? queryErrorMessage(query.error, "读取短信记录失败") : "";

    return { logs, total, loading: query.isFetching, error, refresh: () => void query.refetch() };
}

/** 客户端诊断报告列表：支持关键字、用户、画布 ID、故障指纹与日期范围筛选。 */
export function useClientDiagnosticData(token: string | null, filters: LogSearchFilters, enabled: boolean) {
    const queryKey = [
        "admin",
        "client-diagnostics",
        token,
        enabled,
        filters.keyword,
        filters.userId,
        filters.projectId,
        filters.fingerprint,
        filters.from,
        filters.to,
        filters.page,
        filters.pageSize,
    ] as const;

    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) =>
            fetchAdminClientDiagnostics(
                {
                    ...toClientDiagnosticQuery(filters),
                    page: filters.page,
                    pageSize: filters.pageSize,
                },
                signal,
            ),
        enabled: Boolean(token && enabled),
    });

    const reports: AdminClientDiagnosticSummary[] = query.data?.items || [];
    const total = query.data?.total || 0;
    const error = query.isError ? queryErrorMessage(query.error, "读取客户端诊断报告失败") : "";

    return { reports, total, loading: query.isFetching, error, refresh: () => void query.refetch() };
}
