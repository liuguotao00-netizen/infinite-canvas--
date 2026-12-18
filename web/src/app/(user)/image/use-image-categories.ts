"use client";

import type { Dispatch, MutableRefObject, SetStateAction } from "react";
import { useState } from "react";
import { nanoid } from "nanoid";

import type { GenerationCategory, GenerationLog } from "@/services/generation-history/image-workbench-types";
import { CATEGORY_STORE_KEY, categoryStore, logStore, readStoredCategories, readStoredLogs, serializeLog } from "@/services/generation-history/image-history";

type ImageCategoriesOptions = {
    logs: GenerationLog[];
    setLogs: Dispatch<SetStateAction<GenerationLog[]>>;
    message: { success: (content: string) => void; error: (content: string) => void };
    modal: { confirm: (config: Record<string, unknown>) => void };
    persistHistoryRef: MutableRefObject<(logs: GenerationLog[], categories: GenerationCategory[]) => Promise<void>>;
};

/** 生图分类：读取、增删改与日志分类归属。 */
export function useImageCategories({ logs, setLogs, message, modal, persistHistoryRef }: ImageCategoriesOptions) {
    const [categories, setCategories] = useState<GenerationCategory[]>([]);

    const refreshCategories = async () => setCategories(await readStoredCategories());

    const createCategory = async (name: string) => {
        const trimmedName = name.trim();
        if (!trimmedName) {
            message.error("请输入分类名称");
            return null;
        }
        const existing = categories.find((item) => item.name === trimmedName);
        if (existing) return existing;
        const nextCategory = { id: nanoid(), name: trimmedName, createdAt: Date.now() };
        const nextCategories = [...categories, nextCategory];
        setCategories(nextCategories);
        await categoryStore.setItem(CATEGORY_STORE_KEY, nextCategories);
        await persistHistoryRef.current(logs, nextCategories);
        return nextCategory;
    };

    const renameCategory = async (category: GenerationCategory, name: string) => {
        const trimmedName = name.trim();
        if (!trimmedName) {
            message.error("请输入分类名称");
            return;
        }
        const nextCategories = categories.map((item) => (item.id === category.id ? { ...item, name: trimmedName } : item));
        setCategories(nextCategories);
        await categoryStore.setItem(CATEGORY_STORE_KEY, nextCategories);
        await persistHistoryRef.current(logs, nextCategories);
        message.success("已重命名分类");
    };

    const deleteCategory = (category: GenerationCategory) => {
        modal.confirm({
            title: "删除分类",
            content: `确定删除分类「${category.name}」吗？分类内的生成结果会移至未分类。`,
            okText: "删除",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: async () => {
                const nextCategories = categories.filter((item) => item.id !== category.id);
                const nextLogs = logs.map((log) => ({ ...log, categoryIds: log.categoryIds.filter((id) => id !== category.id) }));
                setCategories(nextCategories);
                setLogs(nextLogs);
                await categoryStore.setItem(CATEGORY_STORE_KEY, nextCategories);
                await Promise.all(nextLogs.map((log) => logStore.setItem(log.id, serializeLog(log))));
                await persistHistoryRef.current(nextLogs, nextCategories);
                message.success("已删除分类");
            },
        });
    };

    const updateLogCategories = async (log: GenerationLog, categoryIds: string[]) => {
        const nextLog = { ...log, categoryIds };
        const nextLogs = logs.map((item) => (item.id === log.id ? nextLog : item));
        setLogs(nextLogs);
        await logStore.setItem(log.id, serializeLog(nextLog));
        await persistHistoryRef.current(nextLogs, categories);
        setLogs(await readStoredLogs());
        message.success(categoryIds.length ? "已更新分类" : "已移至未分类");
    };

    const toggleLogCategory = async (log: GenerationLog, categoryId: string) => {
        const nextCategoryIds = log.categoryIds.includes(categoryId) ? log.categoryIds.filter((id) => id !== categoryId) : [...log.categoryIds, categoryId];
        await updateLogCategories(log, nextCategoryIds);
    };

    return { categories, setCategories, refreshCategories, createCategory, renameCategory, deleteCategory, updateLogCategories, toggleLogCategory };
}
