"use client";

import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App } from "antd";

import { fetchAdminCreditLogs } from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

const defaultPageSize = 10;

export function useAdminCreditLogs() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const clearSession = useUserStore((state) => state.clearSession);
    const [keyword, setKeyword] = useState("");
    const [date, setDate] = useState("");
    const [type, setType] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(defaultPageSize);

    const query = useQuery({
        queryKey: ["admin", "credit-logs", token, keyword, date, type, page, pageSize],
        queryFn: ({ signal }) => fetchAdminCreditLogs( { keyword, date, type: type || undefined, page, pageSize }, signal),
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        if (query.isError) {
            const errorMessage = queryErrorMessage(query.error, "读取日志失败");
            if (errorMessage) message.error(errorMessage);
            if (errorMessage.includes("未登录") || errorMessage.includes("权限不足") || errorMessage.includes("登录状态无效")) clearSession();
        }
    }, [clearSession, message, query.error, query.isError]);

    const updateFilters = (next: Partial<{ keyword: string; date: string; type: string; page: number; pageSize: number }>) => {
        const queryState = { keyword, date, type, page, pageSize, ...next };
        if (next.keyword !== undefined || next.date !== undefined || next.type !== undefined || next.pageSize !== undefined) queryState.page = 1;
        setKeyword(queryState.keyword);
        setDate(queryState.date);
        setType(queryState.type);
        setPage(queryState.page);
        setPageSize(queryState.pageSize);
    };

    const data = query.data;

    return {
        logs: data?.items || [],
        keyword,
        date,
        type,
        page,
        pageSize,
        total: data?.total || 0,
        isLoading: query.isFetching,
        searchLogs: (value = keyword, selectedDate = date) => updateFilters({ keyword: value, date: selectedDate }),
        setType: (value: string) => updateFilters({ type: value }),
        changePage: (value: number) => updateFilters({ page: value }),
        changePageSize: (value: number) => updateFilters({ pageSize: value }),
        resetFilters: () => updateFilters({ keyword: "", date: "", type: "", page: 1, pageSize: defaultPageSize }),
        refreshLogs: () => query.refetch(),
    };
}
