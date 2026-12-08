"use client";

import { Button, Card, Flex, Form, Input, Segmented, Select, Space, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useMemo } from "react";

import { emptySettings } from "@/components/admin-settings/settings-constants";
import type { AdminOpenCatalogItem } from "@/services/api/admin";

import { OpenToggleButton } from "./open-toggle-button";
import { OPEN_MODELS_PAGE_SIZE_OPTIONS, OPEN_MODELS_SECTION_OPTIONS, type OpenModelsSection } from "./types";
import { useOpenModelsPage } from "./use-open-models-page";

const openColumn = (enabledKeys: Set<string>, onToggle: (key: string, enabled: boolean) => void): ColumnsType<AdminOpenCatalogItem>[number] => ({
    title: "开放",
    width: 96,
    render: (_, row) => <OpenToggleButton enabled={enabledKeys.has(row.key)} onChange={(checked) => onToggle(row.key, checked)} />,
});

export function OpenModelsSettingsView() {
    const {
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
    } = useOpenModelsPage();

    const modelColumns = useMemo<ColumnsType<AdminOpenCatalogItem>>(
        () => [
            { title: "显示名称", dataIndex: "key", ellipsis: true, render: (model: string) => resolveModelLabel(model) },
            { title: "模型 ID", dataIndex: "key", ellipsis: true, width: 220 },
            { title: "来源渠道", dataIndex: "source", ellipsis: true },
            openColumn(enabledKeys, toggleRow),
        ],
        [enabledKeys, resolveModelLabel, toggleRow],
    );

    const workflowColumns = useMemo<ColumnsType<AdminOpenCatalogItem>>(
        () => [
            { title: "工作流", dataIndex: "label", ellipsis: true },
            { title: "标识", dataIndex: "key", ellipsis: true },
            { title: "来源渠道", dataIndex: "source", ellipsis: true, width: 180 },
            openColumn(enabledKeys, toggleRow),
        ],
        [enabledKeys, toggleRow],
    );

    const pagination = {
        current: page,
        pageSize,
        total: catalog.total,
        showSizeChanger: true,
        pageSizeOptions: [...OPEN_MODELS_PAGE_SIZE_OPTIONS],
        onChange: changePage,
    };

    const searchPlaceholder = section === "models" ? "搜索模型名称或渠道" : "搜索工作流";

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap>
                        <Segmented value={section} onChange={(value) => changeSection(value as OpenModelsSection)} options={OPEN_MODELS_SECTION_OPTIONS} />
                        <Space wrap>
                            <Select allowClear placeholder="来源渠道" className="min-w-[160px]" options={channelFilterOptions} value={channelId || undefined} onChange={(value) => changeChannel(value)} />
                            <Input.Search allowClear placeholder={searchPlaceholder} className="w-64 max-w-full" value={keywordInput} onChange={(event) => setKeywordInput(event.target.value)} onSearch={applySearch} onClear={clearSearch} />
                            <Button onClick={toggleMatched} disabled={!catalog.matchedKeys.length}>
                                {batchActionLabel}
                            </Button>
                        </Space>
                    </Flex>
                </Card>

                <Card variant="borderless">
                    <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                        <Table
                            rowKey="key"
                            size="small"
                            loading={catalog.isLoading}
                            pagination={pagination}
                            dataSource={catalog.items}
                            locale={{
                                emptyText: section === "models" ? "请先在「渠道设置」中为已启用渠道配置模型" : "请先在「渠道设置」中配置并启用工作流渠道",
                            }}
                            columns={section === "models" ? modelColumns : workflowColumns}
                        />
                    </Form>
                </Card>
            </Flex>
        </main>
    );
}