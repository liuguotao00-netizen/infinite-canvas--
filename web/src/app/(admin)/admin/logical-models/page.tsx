"use client";

import { PlusOutlined } from "@ant-design/icons";
import { App, Button, Card, Popconfirm, Table, Tag, Typography } from "antd";
import { useCallback, useEffect, useState } from "react";

import { LogicalModelEditorModal } from "@/app/(admin)/admin/logical-models/logical-model-editor-modal";
import { deleteAdminLogicalModel, listAdminLogicalModels, type AdminLogicalModel } from "@/services/api/logical-models";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

export default function AdminLogicalModelsPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const loadPublicSettings = useConfigStore((state) => state.loadPublicSettings);
    const [loading, setLoading] = useState(true);
    const [models, setModels] = useState<AdminLogicalModel[]>([]);
    const [editing, setEditing] = useState<AdminLogicalModel | undefined>();
    const [editorOpen, setEditorOpen] = useState(false);

    const reload = useCallback(() => {
        if (!token) return;
        setLoading(true);
        void listAdminLogicalModels(token)
            .then((res) => setModels(res.models || []))
            .catch((error) => message.error(error instanceof Error ? error.message : "读取前台模型失败"))
            .finally(() => setLoading(false));
    }, [message, token]);

    useEffect(() => {
        reload();
    }, [reload]);

    async function handleDelete(row: AdminLogicalModel) {
        if (!token || !row.id) return;
        try {
            await deleteAdminLogicalModel(row.id, token);
            message.success("已删除");
            reload();
            void loadPublicSettings();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除失败");
        }
    }

    return (
        <main className="p-3 md:p-6">
        <Card
            variant="borderless"
            title="前台模型（逻辑模型）"
            extra={
                <Button
                    type="primary"
                    icon={<PlusOutlined />}
                    onClick={() => {
                        setEditing(undefined);
                        setEditorOpen(true);
                    }}
                >
                    新建
                </Button>
            }
        >
            <Typography.Paragraph type="secondary">
                开启「前台模型」功能开关后，创作端只展示此处配置的模型家族；任务创建走 logicalModelId，供应线路在后台路由，不向用户暴露渠道。
            </Typography.Paragraph>
            <Table
                rowKey="id"
                loading={loading}
                dataSource={models}
                pagination={{ pageSize: 20 }}
                columns={[
                    { title: "名称", dataIndex: "name", render: (_, row) => row.name || row.code },
                    { title: "代码", dataIndex: "code", width: 160 },
                    { title: "能力", dataIndex: "capability", width: 88 },
                    {
                        title: "状态",
                        width: 96,
                        render: (_, row) => (row.enabled ? <Tag color="green">启用</Tag> : <Tag>停用</Tag>),
                    },
                    {
                        title: "线路",
                        width: 72,
                        render: (_, row) => row.routes?.filter((route) => route.enabled).length || 0,
                    },
                    {
                        title: "配置",
                        render: (_, row) => (
                            <>
                                {row.configurationError ? <Tag color="red">{row.configurationError}</Tag> : null}
                                {row.availabilityError ? <Tag color="orange">{row.availabilityError}</Tag> : null}
                                {!row.configurationError && !row.availabilityError ? <Tag color="blue">正常</Tag> : null}
                            </>
                        ),
                    },
                    {
                        title: "操作",
                        width: 160,
                        render: (_, row) => (
                            <>
                                <Button
                                    type="link"
                                    size="small"
                                    onClick={() => {
                                        setEditing(row);
                                        setEditorOpen(true);
                                    }}
                                >
                                    编辑
                                </Button>
                                <Popconfirm title="确认删除该前台模型？" onConfirm={() => void handleDelete(row)}>
                                    <Button type="link" size="small" danger>
                                        删除
                                    </Button>
                                </Popconfirm>
                            </>
                        ),
                    },
                ]}
            />
            {token ? (
                <LogicalModelEditorModal
                    open={editorOpen}
                    model={editing}
                    token={token}
                    onClose={() => setEditorOpen(false)}
                    onSaved={() => {
                        reload();
                        void loadPublicSettings();
                    }}
                />
            ) : null}
        </Card>
        </main>
    );
}