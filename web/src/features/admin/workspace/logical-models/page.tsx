import { queryErrorMessage } from "@/shared/api/client";

import { Plus } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Card, Popconfirm, Table, Tag, Typography } from "antd";
import { useEffect, useState } from "react";

import { LogicalModelEditorModal } from "@/features/admin/workspace/logical-models/logical-model-editor-modal";
import { logicalModelPriceSummary } from "@/features/admin/workspace/logical-models/logical-model-pricing";
import { deleteAdminLogicalModel, listAdminLogicalModels, type AdminLogicalModel } from "@/shared/api/logical-models";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

export default function AdminLogicalModelsPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const loadPublicSettings = useConfigStore((state) => state.loadPublicSettings);
    const [editing, setEditing] = useState<AdminLogicalModel | undefined>();
    const [editorOpen, setEditorOpen] = useState(false);

    const query = useQuery({
        queryKey: ["admin", "logical-models", token],
        queryFn: ({ signal }) => listAdminLogicalModels(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取前台模型失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const models = query.data?.models || [];
    const loading = query.isFetching;

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteAdminLogicalModel(id),
        onSuccess: () => {
            message.success("已删除");
            void queryClient.invalidateQueries({ queryKey: ["admin", "logical-models"] });
            void loadPublicSettings();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除失败"),
    });

    function handleDelete(row: AdminLogicalModel) {
        if (!token || !row.id) return;
        deleteMutation.mutate(row.id);
    }

    return (
        <main className="p-3 md:p-6">
        <Card
            variant="borderless"
            title="前台模型（逻辑模型）"
            extra={
                <Button
                    type="primary"
                    icon={<Plus size={14} />}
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
                        title: "定价",
                        render: (_, row) => <Typography.Text className="text-xs">{logicalModelPriceSummary(row)}</Typography.Text>,
                    },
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
                        void queryClient.invalidateQueries({ queryKey: ["admin", "logical-models"] });
                        void loadPublicSettings();
                    }}
                />
            ) : null}
        </Card>
        </main>
    );
}