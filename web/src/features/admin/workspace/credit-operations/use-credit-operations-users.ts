"use client";

import { queryErrorMessage } from "@/shared/api/client";

import { App } from "antd";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { fetchAdminUsers } from "@/features/admin";

/**
 * 算力操作页的调整用户远程搜索：
 * 仅在调整弹窗打开时请求，250ms 防抖并通过 TanStack Query 透传 AbortSignal。
 */
export function useCreditOperationsUsers(input: { token: string; active: boolean }) {
    const { message } = App.useApp();
    const { token, active } = input;
    const [userKeyword, setUserKeyword] = useState("");
    const [debouncedKeyword, setDebouncedKeyword] = useState("");

    useEffect(() => {
        const handle = window.setTimeout(() => setDebouncedKeyword(userKeyword), 250);
        return () => window.clearTimeout(handle);
    }, [userKeyword]);

    const query = useQuery({
        queryKey: ["admin", "users", "credit-operations-search", token, debouncedKeyword],
        queryFn: ({ signal }) => fetchAdminUsers({ keyword: debouncedKeyword, page: 1, pageSize: 20 }, signal),
        enabled: active && Boolean(token),
        retry: false,
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "搜索用户失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    return { users: query.data?.items || [], userKeyword, setUserKeyword };
}
