"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { fetchAdminUsers } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

export function useAdminUserStorage() {
    const token = useUserStore((state) => state.token);
    const [userId, setUserId] = useState("");

    const usersQuery = useQuery({
        queryKey: ["admin", "users", "storage-filter", token],
        queryFn: () => fetchAdminUsers(token, { page: 1, pageSize: 200 }),
        enabled: Boolean(token),
        retry: false,
    });

    return {
        users: usersQuery.data?.items || [],
        usersLoading: usersQuery.isLoading,
        userId,
        setUserId,
    };
}
