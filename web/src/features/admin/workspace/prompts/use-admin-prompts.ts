"use client";

import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App } from "antd";

import {
    createAdminPromptCategory,
    deleteAdminPrompt,
    deleteAdminPromptCategory,
    deleteAdminPrompts,
    fetchAdminPromptCategories,
    fetchAdminPrompts,
    saveAdminPrompt,
    type AdminPromptCategory,
} from "@/features/admin";
import type { Prompt } from "@/shared/api/prompts";
import { useUserStore } from "@/shared/stores/use-user-store";

const defaultPageSize = 10;

export function useAdminPrompts() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.user?.id ?? "");
    const clearSession = useUserStore((state) => state.clearSession);
    const [keyword, setKeyword] = useState("");
    const [category, setCategory] = useState("");
    const [tag, setTag] = useState<string[]>([]);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(defaultPageSize);

    const categoriesQuery = useQuery({
        queryKey: ["admin", "prompt-categories", token],
        queryFn: ({ signal }) => fetchAdminPromptCategories(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const promptsQuery = useQuery({
        queryKey: ["admin", "prompts", token, keyword, category, tag, page, pageSize],
        queryFn: ({ signal }) => fetchAdminPrompts( { keyword, category, tag, page, pageSize }, signal),
        enabled: Boolean(token),
        retry: false,
    });

    const createCategoryMutation = useMutation({
        mutationFn: (payload: { name: string; category?: string; parentId?: string; sortOrder?: number }) => createAdminPromptCategory( payload),
        onSuccess: async (item) => {
            queryClient.setQueryData<AdminPromptCategory[]>(["admin", "prompt-categories", token], (current: AdminPromptCategory[] | undefined) => [...(current || []), item]);
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompt-categories"] });
            message.success("分类已创建");
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "创建分类失败");
        },
    });

    const deleteCategoryMutation = useMutation({
        mutationFn: (category: string) => deleteAdminPromptCategory( category),
        onSuccess: async () => {
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompt-categories"] });
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompts"] });
            message.success("分类已删除");
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "删除分类失败");
        },
    });

    const saveMutation = useMutation({
        mutationFn: (prompt: Partial<Prompt>) => saveAdminPrompt( prompt),
        onSuccess: async (_, prompt) => {
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompt-categories"] });
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompts"] });
            message.success(prompt.id ? "提示词已保存" : "提示词已新增");
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "保存失败");
        },
    });

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteAdminPrompt( id),
        onSuccess: async () => {
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompt-categories"] });
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompts"] });
            message.success("提示词已删除");
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "删除失败");
        },
    });

    const batchDeleteMutation = useMutation({
        mutationFn: (ids: string[]) => deleteAdminPrompts( ids),
        onSuccess: async () => {
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompt-categories"] });
            await queryClient.invalidateQueries({ queryKey: ["admin", "prompts"] });
            message.success("提示词已批量删除");
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "批量删除失败");
        },
    });

    useEffect(() => {
        const error = categoriesQuery.error || promptsQuery.error;
        if (!error) return;
        const errorMessage = error instanceof Error ? error.message : "读取提示词失败";
        message.error(errorMessage);
        if (errorMessage.includes("未登录") || errorMessage.includes("权限不足") || errorMessage.includes("登录状态无效")) clearSession();
    }, [categoriesQuery.error, clearSession, message, promptsQuery.error]);

    const updateFilters = (next: Partial<{ keyword: string; category: string; tag: string[]; page: number; pageSize: number }>) => {
        const queryState = { keyword, category, tag, page, pageSize, ...next };
        if (next.keyword !== undefined || next.category !== undefined || next.tag !== undefined || next.pageSize !== undefined) queryState.page = 1;
        setKeyword(queryState.keyword);
        setCategory(queryState.category);
        setTag(queryState.tag);
        setPage(queryState.page);
        setPageSize(queryState.pageSize);
    };

    const data = promptsQuery.data;

    return {
        categories: categoriesQuery.data || [],
        prompts: data?.items || [],
        tags: data?.tags || [],
        keyword,
        category,
        tag,
        page,
        pageSize,
        total: data?.total || 0,
        isLoading: categoriesQuery.isFetching || promptsQuery.isFetching || saveMutation.isPending || deleteMutation.isPending || batchDeleteMutation.isPending || createCategoryMutation.isPending || deleteCategoryMutation.isPending,
        searchPrompts: (value = keyword) => updateFilters({ keyword: value }),
        changeCategory: (value: string) => updateFilters({ category: value, tag: [] }),
        changeTag: (value: string[]) => updateFilters({ tag: value }),
        changePage: (value: number) => updateFilters({ page: value }),
        changePageSize: (value: number) => updateFilters({ pageSize: value }),
        resetFilters: () => updateFilters({ keyword: "", category: "", tag: [], page: 1, pageSize: defaultPageSize }),
        refreshPrompts: async () => {
            await categoriesQuery.refetch();
            await promptsQuery.refetch();
        },
        createCategory: (payload: { name: string; category?: string; parentId?: string; sortOrder?: number }) => createCategoryMutation.mutateAsync(payload),
        deleteCategory: (category: string) => deleteCategoryMutation.mutateAsync(category),
        savePrompt: (prompt: Partial<Prompt>) => saveMutation.mutateAsync(prompt),
        deletePrompt: (id: string) => deleteMutation.mutateAsync(id),
        deletePrompts: (ids: string[]) => batchDeleteMutation.mutateAsync(ids),
    };
}
