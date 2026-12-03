"use client";

import { ReloadOutlined } from "@ant-design/icons";
import { App, Button, Card, Flex, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { useCallback, useEffect, useState } from "react";

import { fetchAdminSmsLogs, fetchAdminSmsStats, type AdminSmsLog } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const SMS_SCENE_LABEL: Record<string, string> = {
    login: "登录",
    register: "注册",
    reset: "找回密码",
    bind: "换绑手机",
};

const SMS_PROVIDER_LABEL: Record<string, string> = {
    aliyun: "阿里云",
    tencent: "腾讯云",
};

const SMS_STATUS_LABEL: Record<AdminSmsLog["status"], string> = {
    pending: "发送中",
    sent: "成功",
    failed: "失败",
};

function formatTime(value: string) {
    if (!value) return "—";
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format("YYYY-MM-DD HH:mm:ss") : value;
}

export default function AdminSmsLogsPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [stats, setStats] = useState({ todayTotal: 0, todaySent: 0, todayFailed: 0, successRate: 0 });
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [rows, setRows] = useState<AdminSmsLog[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);

    const loadStats = useCallback(async () => {
        if (!token) return;
        try {
            setStats(await fetchAdminSmsStats(token));
        } catch {
            // 统计失败不阻塞列表
        }
    }, [token]);

    const loadLogs = useCallback(async () => {
        if (!token) return;
        setLoading(true);
        try {
            const result = await fetchAdminSmsLogs(token, { page, pageSize });
            setRows(result.items);
            setTotal(result.total);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取短信记录失败");
        } finally {
            setLoading(false);
        }
    }, [message, page, pageSize, token]);

    useEffect(() => {
        void loadStats();
    }, [loadStats]);

    useEffect(() => {
        void loadLogs();
    }, [loadLogs]);

    const columns: ColumnsType<AdminSmsLog> = [
        { title: "手机号", dataIndex: "phoneMasked", width: 130, render: (value) => value || "—" },
        {
            title: "场景",
            dataIndex: "scene",
            width: 100,
            render: (value: string) => SMS_SCENE_LABEL[value] || value || "—",
        },
        {
            title: "厂商",
            dataIndex: "provider",
            width: 100,
            render: (value: string) => SMS_PROVIDER_LABEL[value] || value || "—",
        },
        {
            title: "状态",
            dataIndex: "status",
            width: 96,
            render: (value: AdminSmsLog["status"]) => (
                <Tag color={value === "sent" ? "success" : value === "failed" ? "error" : "default"}>{SMS_STATUS_LABEL[value] || value || "—"}</Tag>
            ),
        },
        {
            title: "耗时(ms)",
            dataIndex: "latencyMs",
            width: 108,
            align: "right",
            render: (value?: number) => (value != null && value > 0 ? value : "—"),
        },
        {
            title: "错误",
            dataIndex: "lastError",
            ellipsis: true,
            render: (value: string) => (
                <Typography.Text type={value ? "danger" : "secondary"} ellipsis={{ tooltip: value || undefined }}>
                    {value || "—"}
                </Typography.Text>
            ),
        },
        {
            title: "时间",
            dataIndex: "createdAt",
            width: 180,
            render: (value: string) => formatTime(value),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" wrap gap={12}>
                        <Typography.Text>
                            今日发送 <Typography.Text strong>{stats.todayTotal}</Typography.Text>，成功{" "}
                            <Typography.Text strong type="success">
                                {stats.todaySent}
                            </Typography.Text>
                            ，失败{" "}
                            <Typography.Text strong type="danger">
                                {stats.todayFailed}
                            </Typography.Text>
                            ，成功率 <Typography.Text strong>{stats.successRate}%</Typography.Text>
                        </Typography.Text>
                        <Button icon={<ReloadOutlined />} onClick={() => void Promise.all([loadStats(), loadLogs()])} loading={loading}>
                            刷新
                        </Button>
                    </Flex>
                </Card>
                <Card variant="borderless" title="短信记录">
                    <Table<AdminSmsLog>
                        rowKey="id"
                        size="middle"
                        loading={loading}
                        columns={columns}
                        dataSource={rows}
                        scroll={{ x: 960 }}
                        pagination={{
                            current: page,
                            pageSize,
                            total,
                            showSizeChanger: true,
                            showTotal: (count) => `共 ${count} 条`,
                            onChange: (nextPage, nextSize) => {
                                setPage(nextPage);
                                setPageSize(nextSize);
                            },
                        }}
                    />
                </Card>
            </Flex>
        </main>
    );
}