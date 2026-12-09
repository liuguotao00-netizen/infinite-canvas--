"use client";

import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Modal } from "antd";

import { deleteAdminStorageObject, fetchAdminStorageObjects, fetchAdminUsers, type AdminStorageObject } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const defaultPageSize = 20;

export function useAdminUserStorage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.token);
    const clearSession = useUserStore((state) => state.clearSession);
    const [userId, setUserId] = useState("");
    const [keyword, setKeyword] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(defaultPageSize);

    const usersQuery = useQuery({
        queryKey: ["admin", "users", "storage-filter", token],
        queryFn: () => fetchAdminUsers(token, { page: 1, pageSize: 200 }),
        enabled: Boolean(token),
        retry: false,
    });

    const query = useQuery({
        queryKey: ["admin", "storage-objects", token, userId, keyword, page, pageSize],
        queryFn: () => fetchAdminStorageObjects(token, { userId, keyword, page, pageSize }),
        enabled: Boolean(token),
        retry: false,
    });

    const deleteMutation = useMutation({
        mutationFn: ({ id, mode }: { id: string; mode: "remote" | "index" }) => deleteAdminStorageObject(token, id, mode),
        onSuccess: async (_, variables) => {
            await queryClient.invalidateQueries({ queryKey: ["admin", "storage-objects"] });
            message.success(variables.mode === "remote" ? "已删除文件与记录" : "已仅删除记录");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除失败"),
    });

    useEffect(() => {
        if (query.isError) {
            const errorMessage = query.error instanceof Error ? query.error.message : "读取存储对象失败";
            message.error(errorMessage);
            if (errorMessage.includes("未登录") || errorMessage.includes("权限不足") || errorMessage.includes("登录状态无效")) clearSession();
        }
    }, [clearSession, message, query.error, query.isError]);

    const updateFilters = (next: Partial<{ userId: string; keyword: string; page: number; pageSize: number }>) => {
        const state = { userId, keyword, page, pageSize, ...next };
        if (next.userId !== undefined || next.keyword !== undefined || next.pageSize !== undefined) state.page = next.page ?? 1;
        setUserId(state.userId);
        setKeyword(state.keyword);
        setPage(state.page);
        setPageSize(state.pageSize);
    };

    const confirmDelete = (item: AdminStorageObject, mode: "remote" | "index") => {
        const title = mode === "remote" ? "删除文件与记录" : "仅删除记录";
        const content =
            mode === "remote"
                ? "将删除对象存储中的文件，并删除索引记录。画布/素材若仍引用该文件可能断链。"
                : "只删除索引记录，对象存储中的文件会保留。画布/素材若仍引用该文件可能断链。";
        Modal.confirm({
            title,
            content: (
                <div className="space-y-2 text-sm">
                    <div>{content}</div>
                    <div className="break-all text-stone-500">路径：{item.objectKey}</div>
                </div>
            ),
            okText: "确认删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: () => deleteMutation.mutateAsync({ id: item.id, mode }),
        });
    };

    return {
        items: query.data?.items || [],
        total: query.data?.total || 0,
        bytes: query.data?.bytes || 0,
        users: usersQuery.data?.items || [],
        userId,
        keyword,
        page,
        pageSize,
        isLoading: query.isLoading || query.isFetching,
        updateFilters,
        refresh: () => query.refetch(),
        confirmDelete,
        deleting: deleteMutation.isPending,
    };
}
