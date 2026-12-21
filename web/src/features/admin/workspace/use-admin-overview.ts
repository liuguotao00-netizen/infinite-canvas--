"use client";

import { App } from "antd";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { Dayjs } from "dayjs";
import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";

import type { AdminAnalytics, AnalyticsFilters } from "@/features/admin";
import { exportAdminAnalytics, fetchAdminAnalytics, fetchAdminSettings, fetchAdminSmsStats, fetchAdminUsers, listAdminAllChannelModels } from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";
import { browserTimeZone, localDefaultRange, localRangePreset } from "@/shared/lib/query-params";

const DEFAULT_RANGE = localDefaultRange();
export const RANGE_PRESETS = [
    { label: "近 7 天", value: 7 },
    { label: "近 30 天", value: 30 },
    { label: "近 90 天", value: 90 },
];
export const TREND_OPTIONS = [
    { label: "任务与请求", value: "volume" },
    { label: "请求质量", value: "quality" },
    { label: "用户活跃", value: "activity" },
];

type AdminSmsStats = { todayTotal: number; todaySent: number; todayFailed: number; todayPending: number; successRate: number };

/**
 * 管理端运营总览的数据与筛选状态：
 * - URL query 是日期/用户/模型/渠道/能力的唯一筛选来源；
 * - 所有请求统一走 TanStack Query，切换条件时自动中止过期请求；
 * - 刷新按钮同时刷新分析与短信。
 */
export function useAdminOverview() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [searchParams, setSearchParams] = useSearchParams();
    const fromDay = searchParams.get("from") || "";
    const toDay = searchParams.get("to") || "";
    const userId = searchParams.get("userId") || "";
    const modelFilter = searchParams.get("model") || "";
    const channelId = searchParams.get("channelId") || "";
    const capability = searchParams.get("capability") || "";

    const [trendMetric, setTrendMetric] = useState("volume");
    const [analysisTab, setAnalysisTab] = useState("models");
    const [exporting, setExporting] = useState(false);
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

    const filters: AnalyticsFilters = useMemo(
        () => ({ from: fromDay || DEFAULT_RANGE.from, to: toDay || DEFAULT_RANGE.to, tz: browserTimeZone(), userId: userId || undefined, model: modelFilter || undefined, channelId: channelId || undefined, capability: capability || undefined }),
        [fromDay, toDay, userId, modelFilter, channelId, capability],
    );

    const analyticsQuery = useQuery({
        queryKey: ["admin", "analytics", token, filters],
        queryFn: ({ signal }) => fetchAdminAnalytics(filters, signal),
        enabled: Boolean(token),
        retry: false,
    });

    const smsQuery = useQuery({
        queryKey: ["admin", "sms-stats", token],
        queryFn: ({ signal }) => fetchAdminSmsStats(undefined, signal),
        enabled: Boolean(token),
        retry: false,
    });

    const settingsQuery = useQuery({
        queryKey: ["admin", "settings", "channel-options", token],
        queryFn: ({ signal }) => fetchAdminSettings(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const usersQuery = useQuery({
        queryKey: ["admin", "overview-users", token, debouncedUserKeyword],
        queryFn: ({ signal }) => fetchAdminUsers({ keyword: debouncedUserKeyword || undefined, page: 1, pageSize: 20 }, signal),
        enabled: Boolean(token),
        retry: false,
    });

    const modelsQuery = useQuery({
        queryKey: ["admin", "overview-models", token, debouncedModelKeyword],
        queryFn: ({ signal }) => listAdminAllChannelModels({ q: debouncedModelKeyword || undefined }, signal),
        enabled: Boolean(token),
        retry: false,
    });

    const data: AdminAnalytics | null = analyticsQuery.data ?? null;
    const loading = analyticsQuery.isPending && Boolean(token);
    const refreshing = analyticsQuery.isFetching && !analyticsQuery.isPending;
    const error = analyticsQuery.isError ? queryErrorMessage(analyticsQuery.error, "读取运营总览失败") : "";
    const smsStats: AdminSmsStats | null = smsQuery.data ?? null;
    const userOptions = (usersQuery.data?.items || []).map((user) => ({ value: user.id, label: user.username || user.id }));
    const channelOptions = (settingsQuery.data?.private.channels || []).map((channel) => ({ value: channel.id, label: channel.name || channel.id }));
    const modelOptions = useMemo(() => {
        const names = new Set<string>();
        (modelsQuery.data?.models || []).forEach((item) => {
            if (item.modelKey) names.add(item.modelKey);
        });
        return [...names].sort();
    }, [modelsQuery.data]);

    const searchUserOptions = (keyword: string) => setUserKeyword(keyword);
    const searchModelOptions = (keyword: string) => setModelKeyword(keyword);

    const load = (silent = false) => {
        if (!token) return;
        void analyticsQuery.refetch();
        if (!silent) queryClient.invalidateQueries({ queryKey: ["admin", "overview-users"] });
    };

    const refreshSmsStats = () => {
        if (!token) return;
        void smsQuery.refetch();
    };

    const patchParams = (patch: Record<string, string>) => {
        const next = new URLSearchParams(searchParams);
        Object.entries(patch).forEach(([key, value]) => {
            if (!value) next.delete(key);
            else next.set(key, value);
        });
        setSearchParams(next, { replace: true });
    };

    const applyPreset = (days: number) => {
        patchParams(localRangePreset(days));
    };

    const runExport = async () => {
        if (!token) return;
        setExporting(true);
        try {
            const blob = await exportAdminAnalytics(filters);
            const url = URL.createObjectURL(blob);
            const link = document.createElement("a");
            link.href = url;
            link.download = `usage-${filters.from}-${filters.to}.csv`;
            link.click();
            window.setTimeout(() => URL.revokeObjectURL(url), 1000);
        } catch (err) {
            void message.error(err instanceof Error ? err.message : "导出失败");
        } finally {
            setExporting(false);
        }
    };

    const applyRange = (start: Dayjs | null, end: Dayjs | null) => {
        if (!start || !end) {
            patchParams({ from: "", to: "" });
            return;
        }
        if (end.diff(start, "day") + 1 > 366) {
            void message.warning("单次最多查询 366 天，请缩小日期范围");
            return;
        }
        patchParams({ from: start.format("YYYY-MM-DD"), to: end.format("YYYY-MM-DD") });
    };

    const refresh = () => {
        load(true);
        refreshSmsStats();
    };

    return {
        token,
        filters,
        fromDay,
        toDay,
        userId,
        modelFilter,
        channelId,
        capability,
        data,
        loading,
        refreshing,
        error,
        trendMetric,
        setTrendMetric,
        analysisTab,
        setAnalysisTab,
        exporting,
        userOptions,
        searchUserOptions,
        searchModelOptions,
        channelOptions,
        modelOptions,
        smsStats,
        load,
        refresh,
        patchParams,
        applyPreset,
        runExport,
        applyRange,
    };
}
