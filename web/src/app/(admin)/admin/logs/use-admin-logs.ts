import { useEffect, useRef, useState } from "react";

import {
    fetchAdminSettings,
    fetchAdminSmsLogs,
    fetchAdminUsers,
    listAdminApiLogs,
    type AdminSmsLog,
    type ApiCallLog,
} from "@/services/api/admin";
import { toApiLogQuery, type LogSearchFilters } from "./log-params";

export type SelectOption = { value: string; label: string };

/** 日志筛选下拉的基础数据：用户、渠道与模型。 */
export function useLogFilterOptions(token: string | null) {
    const [userOptions, setUserOptions] = useState<SelectOption[]>([]);
    const [channelOptions, setChannelOptions] = useState<SelectOption[]>([]);
    const [modelOptions, setModelOptions] = useState<string[]>([]);

    useEffect(() => {
        if (!token) return;
        void fetchAdminUsers(token, { page: 1, pageSize: 100 })
            .then((result) => setUserOptions(result.items.map((user) => ({ value: user.id, label: user.username || user.id }))))
            .catch(() => undefined);
        void fetchAdminSettings(token)
            .then((settings) => {
                const channels = settings.private.channels || [];
                setChannelOptions(channels.map((channel) => ({ value: channel.id, label: channel.name || channel.id })));
                const modelNames = new Set<string>();
                channels.forEach((channel) => channel.models?.forEach((name) => modelNames.add(name)));
                setModelOptions([...modelNames].sort());
            })
            .catch(() => undefined);
    }, [token]);

    return { userOptions, channelOptions, modelOptions };
}

/** 请求明细列表：按 URL 筛选条件拉取，返回加载态与刷新入口。 */
export function useApiLogData(token: string | null, filters: LogSearchFilters, enabled: boolean) {
    const [logs, setLogs] = useState<ApiCallLog[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const [refreshKey, setRefreshKey] = useState(0);
    const sequenceRef = useRef(0);

    useEffect(() => {
        if (!token || !enabled) return;
        const sequence = ++sequenceRef.current;
        setLoading(true);
        setError("");
        void listAdminApiLogs(token, { ...toApiLogQuery(filters), page: filters.page, pageSize: filters.pageSize })
            .then((result) => {
                if (sequence !== sequenceRef.current) return;
                setLogs(result.logs || []);
                setTotal(result.total || 0);
            })
            .catch((err) => {
                if (sequence !== sequenceRef.current) return;
                setError(err instanceof Error ? err.message : "读取请求明细失败");
                setLogs([]);
                setTotal(0);
            })
            .finally(() => sequence === sequenceRef.current && setLoading(false));
    }, [
        token,
        enabled,
        refreshKey,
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
    ]);

    return { logs, setLogs, total, loading, error, refresh: () => setRefreshKey((value) => value + 1) };
}

/** 短信记录列表：与请求明细共享分页和关键字，按短信专属筛选拉取。 */
export function useSmsLogData(token: string | null, filters: LogSearchFilters, enabled: boolean) {
    const [logs, setLogs] = useState<AdminSmsLog[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const [refreshKey, setRefreshKey] = useState(0);
    const sequenceRef = useRef(0);

    useEffect(() => {
        if (!token || !enabled) return;
        const sequence = ++sequenceRef.current;
        setLoading(true);
        setError("");
        void fetchAdminSmsLogs(token, {
            page: filters.page,
            pageSize: filters.pageSize,
            keyword: filters.keyword || undefined,
            scene: filters.smsScene || undefined,
            status: filters.smsStatus || undefined,
            provider: filters.smsProvider || undefined,
            date: filters.smsDate || undefined,
        })
            .then((result) => {
                if (sequence !== sequenceRef.current) return;
                setLogs(result.items || []);
                setTotal(result.total || 0);
            })
            .catch((err) => {
                if (sequence !== sequenceRef.current) return;
                setError(err instanceof Error ? err.message : "读取短信记录失败");
                setLogs([]);
                setTotal(0);
            })
            .finally(() => sequence === sequenceRef.current && setLoading(false));
    }, [token, enabled, refreshKey, filters.keyword, filters.smsScene, filters.smsStatus, filters.smsProvider, filters.smsDate, filters.page, filters.pageSize]);

    return { logs, total, loading, error, refresh: () => setRefreshKey((value) => value + 1) };
}
