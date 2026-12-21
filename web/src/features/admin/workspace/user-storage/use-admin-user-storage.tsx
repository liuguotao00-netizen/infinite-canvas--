"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { fetchAdminUsers, type AdminUser } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

/**
 * 管理端「用户存储」页的用户下拉数据源：
 * 远程关键字搜索 + 250ms 防抖 + TanStack Query 取消过期请求，避免大用户量下固定拉取。
 */
export function useAdminUserStorage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const [userId, setUserIdState] = useState("");
    const [selectedUser, setSelectedUser] = useState<AdminUser | null>(null);
    const [keyword, setKeyword] = useState("");
    const [debouncedKeyword, setDebouncedKeyword] = useState("");

    useEffect(() => {
        const handle = window.setTimeout(() => setDebouncedKeyword(keyword.trim()), 250);
        return () => window.clearTimeout(handle);
    }, [keyword]);

    const query = useQuery({
        queryKey: ["admin", "users", "user-storage-search", token, debouncedKeyword],
        queryFn: ({ signal }) => fetchAdminUsers({ keyword: debouncedKeyword || undefined, page: 1, pageSize: 20 }, signal),
        enabled: Boolean(token),
        retry: false,
    });

    const users = query.data?.items || [];

    const searchUsers = (nextKeyword: string) => {
        setKeyword(nextKeyword);
    };

    const setUserId = (value: string) => {
        const picked = users.find((user) => user.id === value);
        if (picked) setSelectedUser(picked);
        if (!value) setSelectedUser(null);
        setUserIdState(value);
    };

    // 远程搜索会切换候选列表，保留当前已选用户的展示项，避免已选值退化成裸 ID。
    const options = selectedUser && userId && !users.some((user) => user.id === userId) ? [selectedUser, ...users] : users;

    return {
        users: options,
        usersLoading: query.isFetching,
        userId,
        setUserId,
        searchUsers,
    };
}
