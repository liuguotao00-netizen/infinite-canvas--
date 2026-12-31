import { queryErrorMessage } from "@/shared/api/client";

import { formatDateTime } from "@/features/admin/lib/format";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Card, Col, Form, Popconfirm, Row, Select, Space, Tag, Tooltip, Typography } from "antd";
import { RefreshCw } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { cancelAdminOffloadJob, fetchAdminOffloadJobs, type AdminResourceOffloadJob } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

const statusOptions = [
    { value: "pending", label: "等待中" },
    { value: "processing", label: "处理中" },
    { value: "done", label: "已完成" },
    { value: "failed", label: "失败" },
    { value: "cancelled", label: "已取消" },
];

const statusTag: Record<string, { color: string; label: string }> = {
    pending: { color: "gold", label: "等待中" },
    processing: { color: "processing", label: "处理中" },
    done: { color: "success", label: "已完成" },
    failed: { color: "error", label: "失败" },
    cancelled: { color: "default", label: "已取消" },
};


export default function AdminOffloadJobsPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const [status, setStatus] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const queryClient = useQueryClient();

    const query = useQuery({
        queryKey: ["admin", "offload-jobs", token, status, page, pageSize],
        queryFn: ({ signal }) => fetchAdminOffloadJobs({ status, page, pageSize }, signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取补传队列失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const items = query.data?.items || [];
    const total = query.data?.total || 0;
    const loading = query.isFetching;

    const cancelMutation = useMutation({
        mutationFn: (id: string) => cancelAdminOffloadJob(id),
        onSuccess: () => {
            message.success("已取消补传任务");
            void queryClient.invalidateQueries({ queryKey: ["admin", "offload-jobs"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "取消补传任务失败"),
    });

    const changeStatus = (value: string) => {
        setStatus(value);
        setPage(1);
    };

    const cancelJob = (id: string) => {
        if (!token) return;
        cancelMutation.mutate(id);
    };

    const columns: ProColumns<AdminResourceOffloadJob>[] = [
        { title: "任务 ID", dataIndex: "id", width: 180, ellipsis: true },
        { title: "资源 ID", dataIndex: "resourceId", width: 180, ellipsis: true },
        { title: "用户 ID", dataIndex: "userId", width: 180, ellipsis: true },
        {
            title: "状态",
            dataIndex: "status",
            width: 110,
            render: (_, record) => {
                const meta = statusTag[record.status] || { color: "default", label: record.status || "-" };
                return <Tag color={meta.color}>{meta.label}</Tag>;
            },
        },
        { title: "尝试次数", dataIndex: "attempts", width: 100 },
        {
            title: "最近错误",
            dataIndex: "lastError",
            ellipsis: true,
            render: (_, record) => (
                <Typography.Text type={record.lastError ? "danger" : "secondary"} ellipsis={{ tooltip: record.lastError || undefined }}>
                    {record.lastError || "-"}
                </Typography.Text>
            ),
        },
        { title: "创建时间", dataIndex: "createdAt", width: 180, render: (_, record) => formatDateTime(record.createdAt) },
        { title: "更新时间", dataIndex: "updatedAt", width: 180, render: (_, record) => formatDateTime(record.updatedAt) },
        {
            title: "操作",
            width: 100,
            render: (_, record) =>
                record.status === "pending" ? (
                    <Popconfirm title="取消这条等待中的补传任务？" okText="取消任务" cancelText="返回" onConfirm={() => void cancelJob(record.id)}>
                        <Button size="small" danger loading={cancelMutation.isPending && cancelMutation.variables === record.id}>
                            取消
                        </Button>
                    </Popconfirm>
                ) : (
                    "-"
                ),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Space orientation="vertical" size={16} style={{ width: "100%" }}>
                <Card variant="borderless">
                    <Form layout="vertical">
                        <Row gutter={16} align="bottom">
                            <Col flex="240px">
                                <Form.Item label="状态">
                                    <Select allowClear placeholder="全部状态" options={statusOptions} value={status || undefined} onChange={(value) => changeStatus(value || "")} />
                                </Form.Item>
                            </Col>
                            <Col flex="none">
                                <Form.Item>
                                    <Button
                                        onClick={() => {
                                            changeStatus("");
                                        }}
                                    >
                                        重置
                                    </Button>
                                </Form.Item>
                            </Col>
                        </Row>
                    </Form>
                </Card>
                <ProTable<AdminResourceOffloadJob>
                    rowKey="id"
                    loading={loading}
                    dataSource={items}
                    columns={columns}
                    search={false}
                    cardProps={{ variant: "borderless" }}
                    headerTitle={
                        <Space>
                            <Typography.Text strong>补传队列</Typography.Text>
                            <Tag>{total} 条</Tag>
                        </Space>
                    }
                    options={false}
                    toolBarRender={() => [
                        <Tooltip key="refresh" title="刷新">
                            <Button icon={<RefreshCw size={14} />} loading={loading} onClick={() => void query.refetch()} aria-label="刷新" />
                        </Tooltip>,
                    ]}
                    scroll={{ x: 1100 }}
                    pagination={{
                        current: page,
                        pageSize,
                        total,
                        showSizeChanger: true,
                        pageSizeOptions: [10, 20, 50, 100],
                        showTotal: (value) => `共 ${value} 条`,
                        onChange: (nextPage, nextPageSize) => {
                            if (nextPageSize !== pageSize) {
                                setPageSize(nextPageSize);
                                setPage(1);
                                return;
                            }
                            setPage(nextPage);
                        },
                    }}
                />
            </Space>
        </main>
    );
}
