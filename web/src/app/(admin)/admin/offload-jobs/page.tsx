"use client";

import { ReloadOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Card, Col, Form, Popconfirm, Row, Select, Space, Tag, Typography } from "antd";
import dayjs from "dayjs";
import { useEffect, useState } from "react";

import { cancelAdminOffloadJob, fetchAdminOffloadJobs, type AdminResourceOffloadJob } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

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

function formatTime(value: string) {
    if (!value) return "-";
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format("YYYY-MM-DD HH:mm:ss") : value;
}

export default function AdminOffloadJobsPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [items, setItems] = useState<AdminResourceOffloadJob[]>([]);
    const [status, setStatus] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);
    const [cancellingId, setCancellingId] = useState("");

    const load = async (nextStatus = status, nextPage = page, nextPageSize = pageSize) => {
        if (!token) return;
        setLoading(true);
        try {
            const res = await fetchAdminOffloadJobs(token, { status: nextStatus, page: nextPage, pageSize: nextPageSize });
            setItems(res.items || []);
            setTotal(res.total || 0);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取补传队列失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token, status, page, pageSize]);

    const changeStatus = (value: string) => {
        setStatus(value);
        setPage(1);
    };

    const cancelJob = async (id: string) => {
        if (!token) return;
        setCancellingId(id);
        try {
            await cancelAdminOffloadJob(token, id);
            message.success("已取消补传任务");
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "取消补传任务失败");
        } finally {
            setCancellingId("");
        }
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
        { title: "创建时间", dataIndex: "createdAt", width: 180, render: (_, record) => formatTime(record.createdAt) },
        { title: "更新时间", dataIndex: "updatedAt", width: 180, render: (_, record) => formatTime(record.updatedAt) },
        {
            title: "操作",
            width: 100,
            render: (_, record) =>
                record.status === "pending" ? (
                    <Popconfirm title="取消这条等待中的补传任务？" okText="取消任务" cancelText="返回" onConfirm={() => void cancelJob(record.id)}>
                        <Button size="small" danger loading={cancellingId === record.id}>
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
                                    <Space>
                                        <Button
                                            onClick={() => {
                                                changeStatus("");
                                            }}
                                        >
                                            重置
                                        </Button>
                                        <Button type="primary" icon={<ReloadOutlined />} onClick={() => void load()}>
                                            刷新
                                        </Button>
                                    </Space>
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
                    options={{ density: true, setting: true, reload: () => void load() }}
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
