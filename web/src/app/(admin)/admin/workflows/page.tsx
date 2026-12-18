"use client";

import { CheckOutlined, CloseOutlined, DeleteOutlined, EditOutlined, PlusOutlined } from "@ant-design/icons";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Card, Flex, Input, Modal, Segmented, Space, Table, Tag } from "antd";
import { useMemo, useState } from "react";

import { createBlankWorkflow, WorkflowEditorModal, type CreativeWorkflow } from "@/components/workflows/creative-workflow-workspace";
import {
    deleteAdminCreativeWorkflow,
    fetchAdminCreativeWorkflows,
    reviewAdminCreativeWorkflow,
    saveAdminCreativeWorkflow,
} from "@/services/api/admin";
import type { CreativeWorkflowRecord } from "@/services/api/user-config";
import { useEffectiveConfig } from "@/stores/use-config-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { canvasThemes } from "@/lib/canvas-theme";
import { useUserStore } from "@/stores/use-user-store";

type AdminTab = "official" | "pending" | "community";

function recordToAdminWorkflow(record: CreativeWorkflowRecord<CreativeWorkflow>): CreativeWorkflow {
    const data = (record.data || {}) as CreativeWorkflow;
    return {
        ...data,
        id: record.id,
        catalog: (record.catalog as CreativeWorkflow["catalog"]) || "official",
        name: record.name || data.name,
        category: record.category || data.category,
        description: record.description || data.description,
        sort: record.sort,
        editable: true,
    };
}

function workflowToAdminPayload(workflow: CreativeWorkflow, catalog: "official" | "community", enabled: boolean, sort: number): Partial<CreativeWorkflowRecord> {
    return {
        id: workflow.id,
        catalog,
        enabled,
        sort,
        name: workflow.name,
        category: workflow.category,
        description: workflow.description,
        data: workflow,
        createdAt: new Date(workflow.createdAt || Date.now()).toISOString(),
        updatedAt: new Date().toISOString(),
        editable: true,
    };
}

export default function AdminWorkflowsPage() {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.token);
    const effectiveConfig = useEffectiveConfig();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const queryClient = useQueryClient();
    const [tab, setTab] = useState<AdminTab>("official");
    const [editing, setEditing] = useState<CreativeWorkflow | null>(null);
    const [editorOpen, setEditorOpen] = useState(false);
    const [enabled, setEnabled] = useState(true);
    const [sort, setSort] = useState(0);

    const catalogParam = tab === "pending" ? "pending" : tab;
    const query = useQuery({
        queryKey: ["admin", "creative-workflows", catalogParam, token],
        queryFn: () => fetchAdminCreativeWorkflows(token, catalogParam),
        enabled: Boolean(token),
    });

    const items = useMemo(
        () => ((query.data || []) as CreativeWorkflowRecord<CreativeWorkflow>[]).map(recordToAdminWorkflow),
        [query.data],
    );

    const invalidate = () => void queryClient.invalidateQueries({ queryKey: ["admin", "creative-workflows"] });

    const saveMutation = useMutation({
        mutationFn: (workflow: CreativeWorkflow) =>
            saveAdminCreativeWorkflow(
                token,
                workflowToAdminPayload(workflow, tab === "community" ? "community" : "official", enabled, sort),
            ),
        onSuccess: () => {
            invalidate();
            message.success("工作流已保存");
            setEditorOpen(false);
            setEditing(null);
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteAdminCreativeWorkflow(token, id),
        onSuccess: () => {
            invalidate();
            message.success("已删除");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除失败"),
    });

    const reviewMutation = useMutation({
        mutationFn: (payload: { id: string; action: "approve" | "reject"; note?: string }) => reviewAdminCreativeWorkflow(token, payload.id, { action: payload.action, note: payload.note }),
        onSuccess: () => {
            invalidate();
            message.success("审核已处理");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "审核失败"),
    });

    const openCreate = () => {
        const blank = createBlankWorkflow(effectiveConfig);
        setEditing(blank);
        setEnabled(true);
        setSort(items.length + 1);
        setEditorOpen(true);
    };

    const openEdit = (workflow: CreativeWorkflow) => {
        const raw = query.data?.find((item) => item.id === workflow.id);
        setEditing(workflow);
        setEnabled(raw?.enabled !== false);
        setSort(raw?.sort ?? workflow.sort ?? 0);
        setEditorOpen(true);
    };

    return (
        <main className="p-3 md:p-6">
            <Card variant="borderless">
                <Flex justify="space-between" align="center" gap={12} wrap="wrap" className="mb-3">
                    <Segmented
                        value={tab}
                        onChange={(value) => setTab(value as AdminTab)}
                        options={[
                            { value: "official", label: "官方工作流" },
                            { value: "pending", label: "待审核" },
                            { value: "community", label: "社区工作流" },
                        ]}
                    />
                    {tab === "official" ? (
                        <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
                            新建官方工作流
                        </Button>
                    ) : null}
                </Flex>
                <Table
                    rowKey="id"
                    loading={query.isLoading}
                    dataSource={items}
                    pagination={{ pageSize: 20 }}
                    rowClassName={(row) => {
                        const raw = query.data?.find((item) => item.id === row.id);
                        return raw?.enabled === false && tab !== "pending" ? "opacity-50" : "";
                    }}
                    columns={[
                        { title: "名称", dataIndex: "name" },
                        { title: "分类", dataIndex: "category", width: 140 },
                        {
                            title: "作者",
                            width: 120,
                            render: (_, row) => {
                                const raw = query.data?.find((item) => item.id === row.id);
                                const name = raw?.ownerDisplayName?.trim();
                                if (name) return name;
                                if (raw?.ownerUserId) return raw.ownerUserId.slice(0, 8);
                                return "—";
                            },
                        },
                        {
                            title: "状态",
                            width: 120,
                            render: (_, row) => {
                                const raw = query.data?.find((item) => item.id === row.id);
                                if (tab === "pending") return <Tag color="processing">待审核</Tag>;
                                if (raw?.enabled === false) return <Tag color="default">已下架</Tag>;
                                return <Tag color={row.catalog === "official" ? "blue" : "geekblue"}>{row.catalog === "official" ? "官方" : "社区"}</Tag>;
                            },
                        },
                        { title: "排序", dataIndex: "sort", width: 80 },
                        {
                            title: "操作",
                            width: tab === "pending" ? 220 : 160,
                            render: (_, row) =>
                                tab === "pending" ? (
                                    <Space>
                                        <Button
                                            type="primary"
                                            size="small"
                                            icon={<CheckOutlined />}
                                            onClick={() => reviewMutation.mutate({ id: row.id, action: "approve" })}
                                        >
                                            通过
                                        </Button>
                                        <Button
                                            size="small"
                                            danger
                                            icon={<CloseOutlined />}
                                            onClick={() => {
                                                let note = "";
                                                modal.confirm({
                                                    title: "驳回提报",
                                                    content: <Input.TextArea rows={3} placeholder="驳回原因（可选）" onChange={(event) => (note = event.target.value)} />,
                                                    onOk: () => reviewMutation.mutateAsync({ id: row.id, action: "reject", note }),
                                                });
                                            }}
                                        >
                                            驳回
                                        </Button>
                                    </Space>
                                ) : (
                                    <Space>
                                        <Button size="small" icon={<EditOutlined />} onClick={() => openEdit(row)}>
                                            编辑
                                        </Button>
                                        <Button
                                            size="small"
                                            danger
                                            icon={<DeleteOutlined />}
                                            onClick={() =>
                                                modal.confirm({
                                                    title: "删除工作流",
                                                    content: `确定删除「${row.name}」吗？`,
                                                    onOk: () => deleteMutation.mutate(row.id),
                                                })
                                            }
                                        >
                                            删除
                                        </Button>
                                    </Space>
                                ),
                        },
                    ]}
                />
            </Card>
            <WorkflowEditorModal
                open={editorOpen}
                workflow={editing}
                modelConfig={effectiveConfig}
                theme={theme}
                adminMeta={
                    tab !== "pending"
                        ? {
                              enabled,
                              sort,
                              onEnabledChange: setEnabled,
                              onSortChange: setSort,
                          }
                        : undefined
                }
                onChange={setEditing}
                onCancel={() => {
                    setEditorOpen(false);
                    setEditing(null);
                }}
                onSave={(workflow) => saveMutation.mutate(workflow)}
            />
        </main>
    );
}