"use client";

import { App } from "antd";
import { useCallback, useEffect, useState } from "react";

import { fetchAdminOpenCatalog, type AdminOpenCatalogItem } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

import type { OpenModelsSection } from "./types";

type CatalogQuery = {
    section: OpenModelsSection;
    keyword: string;
    channelId: string;
    page: number;
    pageSize: number;
};

export function useOpenModelsCatalog({ section, keyword, channelId, page, pageSize }: CatalogQuery) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [items, setItems] = useState<AdminOpenCatalogItem[]>([]);
    const [total, setTotal] = useState(0);
    const [matchedKeys, setMatchedKeys] = useState<string[]>([]);
    const [isLoading, setIsLoading] = useState(false);

    const loadCatalog = useCallback(async () => {
        if (!token) return;
        setIsLoading(true);
        try {
            const result = await fetchAdminOpenCatalog(token, {
                type: section,
                keyword: keyword.trim() || undefined,
                channelId: channelId || undefined,
                page,
                pageSize,
            });
            setItems(result.items);
            setTotal(result.total);
            setMatchedKeys(result.matchedKeys);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取开放目录失败");
        } finally {
            setIsLoading(false);
        }
    }, [token, section, keyword, channelId, page, pageSize, message]);

    useEffect(() => {
        void loadCatalog();
    }, [loadCatalog]);

    return { items, total, matchedKeys, isLoading };
}