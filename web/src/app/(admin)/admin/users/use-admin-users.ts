"use client";

import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Modal } from "antd";

import {
    adjustAdminUserPoolCredits,
    bulkDisableAdminUsers,
    deleteAdminUser,
    fetchAdminUserGroups,
    fetchAdminUsers,
    revokeAdminUserSessions,
    saveAdminUser,
    setAdminUserGroup,
    type AdminCreditPool,
    type AdminUser,
    type AdminUserGroup,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const defaultPageSize = 10;

type UserFilters = {
    keyword: string;
    role: string;
    status: string;
    group: string;
    page: number;
    pageSize: number;
};

export function useAdminUsers() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.token);
    const clearSession = useUserStore((state) => state.clearSession);
    const [keyword, setKeyword] = useState("");
    const [role, setRole] = useState("");
    const [status, setStatus] = useState("");
    const [group, setGroup] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(defaultPageSize);
    const [selectedIds, setSelectedIds] = useState<string[]>([]);

    const query = useQuery({
        queryKey: ["admin", "users", token, keyword, role, status, group, page, pageSize],
        queryFn: () => fetchAdminUsers(token, { keyword, role, status, group, page, pageSize }),
        enabled: Boolean(token),
        retry: false,
    });

    const groupsQuery = useQuery({
        queryKey: ["admin", "user-groups", token],
        queryFn: () => fetchAdminUserGroups(token),
        enabled: Boolean(token),
        retry: false,
    });

    const invalidateUsers = () => queryClient.invalidateQueries({ queryKey: ["admin", "users"] });

    const saveMutation = useMutation({
        mutationFn: async (user: Partial<AdminUser> & { password?: string; previousGroup?: string }) => {
            const previousGroup = user.previousGroup;
            const payload = { ...user };
            delete payload.previousGroup;
            delete payload.creditAccount;
            delete payload.availableMicrocredits;
            delete payload.reservedMicrocredits;
            delete payload.imageAvailableMicrocredits;
            delete payload.imageReservedMicrocredits;
            delete payload.videoAvailableMicrocredits;
            delete payload.videoReservedMicrocredits;
            const saved = await saveAdminUser(token, payload);
            const id = payload.id || saved?.id;
            const next = (payload.userGroup || "").trim() || "default";
            const prev = (previousGroup || "").trim() || "default";
            if (id && next !== prev) {
                try {
                    await setAdminUserGroup(token, id, next);
                } catch (error) {
                    await invalidateUsers();
                    const reason = error instanceof Error ? error.message : "用户组更新失败";
                    throw new Error(`用户已保存，但用户组未更新：${reason}`);
                }
            }
            return saved;
        },
        onSuccess: async (_, user) => {
            await invalidateUsers();
            await queryClient.invalidateQueries({ queryKey: ["admin", "users", "detail"] });
            message.success(user.id ? "用户已保存" : "用户已新增");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteAdminUser(token, id),
        onSuccess: async () => {
            await invalidateUsers();
            message.success("用户已删除");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除失败"),
    });

    const creditMutation = useMutation({
        mutationFn: ({ id, credits, note, pool }: { id: string; credits: number; note: string; pool?: AdminCreditPool }) =>
            adjustAdminUserPoolCredits(token, id, { pool: pool || "general", credits, deltaCredits: credits, note }),
        onSuccess: async () => {
            await invalidateUsers();
            await queryClient.invalidateQueries({ queryKey: ["admin", "users", "detail"] });
            message.success("算力点已调整");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "调整失败"),
    });

    const bulkDisableMutation = useMutation({
        mutationFn: (ids: string[]) => bulkDisableAdminUsers(token, ids),
        onSuccess: async (result) => {
            await invalidateUsers();
            setSelectedIds([]);
            const count = result.disabled ?? result.disabledCount ?? 0;
            if (count > 0) message.success(`已禁用 ${count} 个用户`);
            else message.warning("没有用户被禁用");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "批量禁用失败"),
    });

    const revokeMutation = useMutation({
        mutationFn: (id: string) => revokeAdminUserSessions(token, id),
        onSuccess: async () => {
            await invalidateUsers();
            message.success("已强制下线该用户全部设备");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "下线失败"),
    });

    useEffect(() => {
        if (query.isError) {
            const errorMessage = query.error instanceof Error ? query.error.message : "读取用户失败";
            message.error(errorMessage);
            if (errorMessage.includes("未登录") || errorMessage.includes("权限不足") || errorMessage.includes("登录状态无效")) clearSession();
        }
    }, [clearSession, message, query.error, query.isError]);

    const updateFilters = (next: Partial<UserFilters>) => {
        const queryState = { keyword, role, status, group, page, pageSize, ...next };
        const filtersChanged = next.keyword !== undefined || next.role !== undefined || next.status !== undefined || next.group !== undefined || next.pageSize !== undefined;
        if (filtersChanged) queryState.page = next.page ?? 1;
        if (filtersChanged) setSelectedIds([]);
        setKeyword(queryState.keyword);
        setRole(queryState.role);
        setStatus(queryState.status);
        setGroup(queryState.group);
        setPage(queryState.page);
        setPageSize(queryState.pageSize);
    };

    const data = query.data;
    const groups: AdminUserGroup[] = groupsQuery.data?.groups || [];

    return {
        users: data?.items || [],
        groups,
        keyword,
        role,
        status,
        group,
        page,
        pageSize,
        total: data?.total || 0,
        selectedIds,
        setSelectedIds,
        isLoading: query.isFetching || saveMutation.isPending || deleteMutation.isPending || creditMutation.isPending || revokeMutation.isPending || bulkDisableMutation.isPending,
        searchUsers: (value = keyword) => updateFilters({ keyword: value }),
        changeRole: (value: string) => updateFilters({ role: value }),
        changeStatus: (value: string) => updateFilters({ status: value }),
        changeGroup: (value: string) => updateFilters({ group: value }),
        changePage: (value: number) => updateFilters({ page: value }),
        changePageSize: (value: number) => updateFilters({ pageSize: value }),
        resetFilters: () => updateFilters({ keyword: "", role: "", status: "", group: "", page: 1, pageSize: defaultPageSize }),
        refreshUsers: () => query.refetch(),
        saveUser: (user: Partial<AdminUser> & { password?: string; previousGroup?: string }) => saveMutation.mutateAsync(user),
        adjustCredits: (id: string, credits: number, note: string, pool: AdminCreditPool = "general") => creditMutation.mutateAsync({ id, credits, note, pool }),
        deleteUser: (id: string) => deleteMutation.mutateAsync(id),
        bulkDisable: (ids = selectedIds) => {
            if (!ids.length) return Promise.resolve(false);
            return new Promise<boolean>((resolve, reject) => {
                Modal.confirm({
                    title: `禁用选中的 ${ids.length} 个用户？`,
                    content: "这些用户将被禁用并清除登录态。流水与任务会保留。",
                    okText: "确认禁用",
                    okButtonProps: { danger: true },
                    cancelText: "取消",
                    onOk: async () => {
                        try {
                            await bulkDisableMutation.mutateAsync(ids);
                            resolve(true);
                        } catch (error) {
                            reject(error);
                            throw error;
                        }
                    },
                    onCancel: () => resolve(false),
                });
            });
        },
        revokeSessions: (user: AdminUser) => {
            Modal.confirm({
                title: "强制下线",
                content: `确认下线用户「${user.username}」的全部登录设备？`,
                okText: "确认下线",
                onOk: () => revokeMutation.mutateAsync(user.id),
            });
        },
    };
}
