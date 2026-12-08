"use client";

import { DeleteOutlined, PlusOutlined, SaveOutlined } from "@ant-design/icons";
import { Button, Flex, InputNumber, Select, Space, Table, Typography, type FormInstance } from "antd";
import { useMemo } from "react";

import { videoResolutionOptions } from "@/components/video-settings-panel";
import { uniqueModels } from "@/components/admin-settings/settings-normalize";
import type { AdminModelChannel, AdminModelCost, AdminSettings } from "@/services/api/admin";
import Link from "next/link";

type ModelCostTableProps = {
    form: FormInstance<AdminSettings>;
    modelCosts: AdminModelCost[];
    setModelCosts: (items: AdminModelCost[]) => void;
    publicModels: string[];
    publicVideoModels: Set<string>;
    publicWorkflows: string[];
    channels: AdminModelChannel[];
    modelLabel: (model: string, channel?: { protocol?: string; baseUrl?: string } | null) => string;
    onSave?: () => void;
    saving?: boolean;
};

type ModelCostRow = {
    key: string;
    model: string;
    label: string;
    resolution?: string;
    credits: number;
    kind: "model" | "workflow" | "resolution" | "add";
    children?: ModelCostRow[];
};

export function ModelCostTable({ form, modelCosts, setModelCosts, publicModels, publicVideoModels, publicWorkflows, channels, modelLabel, onSave, saving }: ModelCostTableProps) {
    const billableModels = useMemo(() => uniqueModels(publicModels), [publicModels]);
    const billableWorkflows = useMemo(() => uniqueModels(publicWorkflows), [publicWorkflows]);
    const billableItems = useMemo(
        () => [
            ...billableModels.map((model) => ({ key: `model:${model}`, model, kind: "model" as const })),
            ...billableWorkflows.map((workflow) => ({ key: `workflow:${workflow}`, model: workflow, kind: "workflow" as const })),
        ],
        [billableModels, billableWorkflows],
    );
    const labelFor = (model: string) =>
        modelLabel(
            model,
            channels.find((channel) => channel.protocol === "autodl" && channel.models.includes(model)),
        );

    return (
        <>
            <Flex justify="space-between" align="center" gap={12} wrap className="mb-4">
                <Typography.Title level={5} className="!mb-0">
                    模型／工作流算力点
                </Typography.Title>
                {onSave ? (
                    <Button type="primary" icon={<SaveOutlined />} loading={saving} onClick={onSave}>
                        保存算力点
                    </Button>
                ) : null}
            </Flex>
            {!billableItems.length ? (
                <Typography.Paragraph type="secondary" className="!mb-0">
                    当前没有可配置项。请先在
                    <Link href="/admin/open-models" className="mx-1">
                        模型开放
                    </Link>
                    中配置并保存；仅在渠道里拉取模型不会自动出现在此列表。
                </Typography.Paragraph>
            ) : null}
            <Table
                rowKey="key"
                pagination={false}
                size="small"
                className={billableItems.length ? undefined : "hidden"}
                dataSource={
                    billableItems.map((item) => {
                        const video = item.kind === "model" && publicVideoModels.has(item.model);
                        return {
                            key: item.key,
                            model: item.model,
                            label: item.kind === "workflow" ? item.model : labelFor(item.model),
                            credits: modelCostCredits(modelCosts, item.model),
                            kind: item.kind,
                            children: video
                                ? [
                                      ...modelCosts
                                          .filter((cost) => cost.model === item.model && cost.resolution)
                                          .map((cost, index) => ({ key: `${item.model}:${cost.resolution}:${index}`, model: item.model, label: "", resolution: cost.resolution || "", credits: cost.credits, kind: "resolution" as const })),
                                      { key: `${item.model}:add`, model: item.model, label: "", resolution: "", credits: 0, kind: "add" as const },
                                  ]
                                : undefined,
                        };
                    }) as ModelCostRow[]
                }
                columns={[
                    {
                        title: "模型 / 工作流",
                        dataIndex: "model",
                        render: (_, item) =>
                            item.kind === "resolution" ? (
                                <div className="flex items-center gap-2">
                                    <span>└─</span>
                                    <Select
                                        className="!w-32"
                                        placeholder="选择分辨率"
                                        value={item.resolution || undefined}
                                        options={videoResolutionOptions.map((option) => ({
                                            ...option,
                                            disabled: option.value !== item.resolution && modelCosts.some((cost) => cost.model === item.model && cost.resolution === option.value),
                                        }))}
                                        onChange={(resolution) => setModelCost(form, setModelCosts, item.model, item.credits, resolution, item.resolution)}
                                    />
                                    <Button danger type="text" icon={<DeleteOutlined />} onClick={() => removeModelCost(form, setModelCosts, item.model, item.resolution || "")} />
                                </div>
                            ) : item.kind === "add" ? (
                                <div className="flex items-center gap-2">
                                    <span>└─</span>
                                    <Button
                                        type="link"
                                        className="!px-0"
                                        icon={<PlusOutlined />}
                                        disabled={videoResolutionOptions.every((option) => modelCosts.some((cost) => cost.model === item.model && cost.resolution === option.value))}
                                        onClick={() => addModelResolutionCost(form, setModelCosts, item.model)}
                                    >
                                        添加分辨率
                                    </Button>
                                </div>
                            ) : (
                                <span title={item.label}>{item.label}</span>
                            ),
                    },
                    {
                        title: (
                            <span className="grid leading-tight">
                                <span>计费单价</span>
                                <span className="text-xs font-normal text-[var(--ant-color-text-secondary)]">视频模型按秒，工作流按次</span>
                            </span>
                        ),
                        dataIndex: "credits",
                        width: 220,
                        render: (_, item) =>
                            item.kind === "add" ? null : (
                                <Space.Compact className="!w-full">
                                    <InputNumber
                                        min={0}
                                        step={0.01}
                                        precision={2}
                                        className="!w-full"
                                        value={item.credits}
                                        onChange={(value) => setModelCost(form, setModelCosts, item.model, Number(value) || 0, item.resolution || "", item.resolution || "")}
                                    />
                                    <span className="flex h-8 items-center rounded-r-md border border-l-0 border-stone-200 bg-stone-50 px-3 text-sm text-stone-500 dark:border-stone-700 dark:bg-stone-900 dark:text-stone-300">点</span>
                                </Space.Compact>
                            ),
                    },
                ]}
                expandable={{
                    showExpandColumn: false,
                    expandedRowKeys: publicModels.filter((model) => publicVideoModels.has(model)),
                    indentSize: 16,
                }}
            />
        </>
    );
}

function modelCostCredits(items: AdminModelCost[], model: string, resolution = "") {
    return items.find((item) => item.model === model && (item.resolution || "") === resolution)?.credits || 0;
}

function setModelCost(form: FormInstance<AdminSettings>, setModelCosts: (items: AdminModelCost[]) => void, model: string, credits: number, resolution = "", previousResolution = resolution) {
    const current = (form.getFieldValue(["public", "modelChannel", "modelCosts"]) || []) as AdminModelCost[];
    const next = current.filter((item) => item.model !== model || (item.resolution || "") !== previousResolution);
    next.push({ model, resolution, credits: Math.max(0, credits) });
    form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
    setModelCosts(next);
}

function addModelResolutionCost(form: FormInstance<AdminSettings>, setModelCosts: (items: AdminModelCost[]) => void, model: string) {
    const current = (form.getFieldValue(["public", "modelChannel", "modelCosts"]) || []) as AdminModelCost[];
    const resolution = videoResolutionOptions.find((option) => !current.some((item) => item.model === model && item.resolution === option.value))?.value;
    if (resolution) setModelCost(form, setModelCosts, model, 0, resolution);
}

function removeModelCost(form: FormInstance<AdminSettings>, setModelCosts: (items: AdminModelCost[]) => void, model: string, resolution: string) {
    const current = (form.getFieldValue(["public", "modelChannel", "modelCosts"]) || []) as AdminModelCost[];
    const next = current.filter((item) => item.model !== model || item.resolution !== resolution);
    form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
    setModelCosts(next);
}
