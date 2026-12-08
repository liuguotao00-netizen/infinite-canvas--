"use client";

import { Form } from "antd";
import { useCallback, useMemo, useState } from "react";

import { useChannelCatalog } from "@/components/admin-settings/use-channel-catalog";
import { isWorkflowProtocol } from "@/lib/model-channel";
import type { AdminSettings } from "@/services/api/admin";

import type { OpenModelsSection } from "./types";
import { useOpenModelsCatalog } from "./use-open-models-catalog";
import { useOpenModelsSettings } from "./use-open-models-settings";

const DEFAULT_PAGE_SIZE = 20;

export function useOpenModelsPage() {
    const [form] = Form.useForm<AdminSettings>();
    const { channels, availableModels, availableWorkflows, setModelsEnabled, setWorkflowsEnabled } = useOpenModelsSettings(form);
    const { modelLabel } = useChannelCatalog(channels);

    const [section, setSection] = useState<OpenModelsSection>("models");
    const [keywordInput, setKeywordInput] = useState("");
    const [keyword, setKeyword] = useState("");
    const [channelId, setChannelId] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(DEFAULT_PAGE_SIZE);

    const catalog = useOpenModelsCatalog({ section, keyword, channelId, page, pageSize });

    const enabledKeys = useMemo(() => new Set(section === "models" ? availableModels : availableWorkflows), [section, availableModels, availableWorkflows]);

    const channelFilterOptions = useMemo(
        () =>
            channels
                .filter((channel) => channel.enabled && (section === "models" ? !isWorkflowProtocol(channel.protocol) : isWorkflowProtocol(channel.protocol)))
                .map((channel) => ({ label: channel.name || "未命名渠道", value: channel.id })),
        [channels, section],
    );

    const resolveModelLabel = useCallback(
        (model: string) =>
            modelLabel(
                model,
                channels.find((channel) => channel.protocol === "autodl" && channel.models.includes(model)),
            ),
        [channels, modelLabel],
    );

    const allMatchedEnabled = catalog.matchedKeys.length > 0 && catalog.matchedKeys.every((key) => enabledKeys.has(key));

    const resetFilters = () => {
        setKeywordInput("");
        setKeyword("");
        setChannelId("");
        setPage(1);
    };

    const changeSection = (next: OpenModelsSection) => {
        setSection(next);
        resetFilters();
    };

    const applySearch = (value?: string) => {
        setKeyword((value ?? keywordInput).trim());
        setPage(1);
    };

    const clearSearch = () => {
        setKeywordInput("");
        setKeyword("");
        setPage(1);
    };

    const changeChannel = (value?: string) => {
        setChannelId(value || "");
        setPage(1);
    };

    const changePage = (nextPage: number, nextPageSize: number) => {
        setPage(nextPage);
        setPageSize(nextPageSize);
    };

    const toggleMatched = useCallback(() => {
        if (section === "models") {
            setModelsEnabled(catalog.matchedKeys, !allMatchedEnabled);
            return;
        }
        setWorkflowsEnabled(catalog.matchedKeys, !allMatchedEnabled);
    }, [allMatchedEnabled, catalog.matchedKeys, section, setModelsEnabled, setWorkflowsEnabled]);

    const toggleRow = useCallback(
        (key: string, enabled: boolean) => {
            if (section === "models") {
                setModelsEnabled([key], enabled);
                return;
            }
            setWorkflowsEnabled([key], enabled);
        },
        [section, setModelsEnabled, setWorkflowsEnabled],
    );

    const batchActionLabel = allMatchedEnabled ? "关闭当前列表" : "启用当前列表";

    return {
        form,
        section,
        keywordInput,
        channelId,
        page,
        pageSize,
        channelFilterOptions,
        catalog,
        enabledKeys,
        resolveModelLabel,
        batchActionLabel,
        changeSection,
        setKeywordInput,
        applySearch,
        clearSearch,
        changeChannel,
        changePage,
        toggleMatched,
        toggleRow,
    };
}