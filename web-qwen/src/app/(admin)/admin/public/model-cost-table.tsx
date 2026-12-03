"use client";

import { DeleteOutlined, PlusOutlined } from "@ant-design/icons";
import { Button, InputNumber, Select, Space, Table, Typography, type FormInstance } from "antd";
import { useMemo } from "react";

import { videoResolutionOptions } from "@/components/video-settings-panel";
import { uniqueModels } from "@/components/admin-settings/settings-normalize";
import { isWorkflowProtocol } from "@/lib/model-channel";
import type { AdminModelChannel, AdminModelCost, AdminSettings } from "@/services/api/admin";
import { filterChannelModelsByCapability } from "@/stores/use-config-store";

type ModelCostTableProps = {
    form: FormInstance<AdminSettings>;
    modelCosts: AdminModelCost[];
    setModelCosts: (items: AdminModelCost[]) => void;
    publicModels: string[];
    publicVideoModels: Set<string>;
    publicWorkflows: string[];
    channels: AdminModelChannel[];
    modelLabel: (model: string, channel?: { protocol?: string; baseUrl?: string } | null) => string;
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

export function ModelCostTable({ form, modelCosts, setModelCosts, publicModels, publicVideoModels, publicWorkflows, channels, modelLabel }: ModelCostTableProps) {
    const orderedPublicModels = useMemo(
        () => uniqueModels([...publicVideoModels, ...(["audio", "image", "text"] as const).flatMap((capability) => filterChannelModelsByCapability(channels, capability, publicModels)), ...publicModels]),
        [channels, publicModels, publicVideoModels],
    );
    const labelFor = (model: string) =>
        modelLabel(
            model,
            channels.find((channel) => channel.protocol === "autodl" && channel.models.includes(model)),
        );

    return (
        <>
            <Typography.Title level={5}>模型／工作流算力点</Typography.Title>
            <Table
                rowKey="key"
                pagination={false}
                size="small"
                dataSource={
                    [
                        ...orderedPublicModels.map((model) => {
                            const video = publicVideoModels.has(model);
                            return {
                                key: model,
                                model,
                                label: labelFor(model),
                                credits: modelCostCredits(modelCosts, model),
                                kind: "model",
                                children: video
                                    ? [
                                          ...modelCosts
                                              .filter((cost) => cost.model === model && cost.resolution)
                                              .map((cost, index) => ({ key: `${model}:${cost.resolution}:${index}`, model, label: "", resolution: cost.resolution || "", credits: cost.credits, kind: "resolution" })),
                                          { key: `${model}:add`, model, label: "", resolution: "", credits: 0, kind: "add" },
                                      ]
                                    : undefined,
                            };
                        }),
                        ...channels.flatMap((channel) =>
                            isWorkflowProtocol(channel.protocol)
                                ? (channel.workflows || [])
                                      .filter((entry) => entry.enabled && publicWorkflows.includes(`workflow:system:${channel.id}:${entry.kind}:${entry.workflowId}`))
                                      .map((entry) => {
                                          const model = `workflow:system:${channel.id}:${entry.kind}:${entry.workflowId}`;
                                          return { key: model, model, label: `${channel.name} · ${entry.title || entry.workflowId}（工作流）`, credits: modelCostCredits(modelCosts, model), kind: "workflow" };
                                      })
                                : [],
                        ),
                    ] as ModelCostRow[]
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
