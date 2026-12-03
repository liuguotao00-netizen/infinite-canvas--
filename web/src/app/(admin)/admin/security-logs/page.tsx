"use client";

import { ReloadOutlined } from "@ant-design/icons";
import { App, Button, Card, Flex, Segmented, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { useCallback, useEffect, useState } from "react";

import { fetchAdminLoginLogs, fetchAdminRiskEvents, type AdminLoginLog, type AdminRiskEvent } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const LOGIN_METHOD_LABEL: Record<string, string> = {
    password: "密码",
    sms: "短信",
    register: "注册",
};

const LOGIN_RESULT_LABEL: Record<string, string> = {
    success: "成功",
    fail: "失败",
    failure: "失败",
};

const RISK_TYPE_LABEL: Record<string, string> = {
    sms_rate_limit: "短信限流",
    sms_blacklist: "黑名单",
    sms_captcha: "验证码失败",
    sms_cooldown: "发送冷却",
    login_lock: "登录锁定",
};

const SMS_SCENE_LABEL: Record<string, string> = {
    login: "登录",
    register: "注册",
    reset: "找回密码",
    bind: "换绑手机",
};

function formatTime(value: string) {
    if (!value) return "—";
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format("YYYY-MM-DD HH:mm:ss") : value;
}

export default function AdminSecurityLogsPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [tab, setTab] = useState<"login" | "risk">("login");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [loginRows, setLoginRows] = useState<AdminLoginLog[]>([]);
    const [riskRows, setRiskRows] = useState<AdminRiskEvent[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);

    const loadLogs = useCallback(async () => {
        if (!token) return;
        setLoading(true);
        try {
            if (tab === "login") {
                const result = await fetchAdminLoginLogs(token, { page, pageSize });
                setLoginRows(result.items);
                setTotal(result.total);
                return;
            }
            const result = await fetchAdminRiskEvents(token, { page, pageSize });
            setRiskRows(result.items);
            setTotal(result.total);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取安全日志失败");
        } finally {
            setLoading(false);
        }
    }, [message, page, pageSize, tab, token]);

    useEffect(() => {
        void loadLogs();
    }, [loadLogs]);

    const loginColumns: ColumnsType<AdminLoginLog> = [
        { title: "用户", dataIndex: "username", width: 140, render: (value) => value || "—" },
        {
            title: "方式",
            dataIndex: "method",
            width: 110,
            render: (value: string) => LOGIN_METHOD_LABEL[value] || value || "—",
        },
        {
            title: "结果",
            dataIndex: "result",
            width: 96,
            render: (value: string) => (
                <Tag color={value === "success" ? "success" : value === "fail" || value === "failure" ? "error" : "default"}>{LOGIN_RESULT_LABEL[value] || value || "—"}</Tag>
            ),
        },
        {
            title: "原因",
            dataIndex: "reason",
            ellipsis: true,
            render: (value: string) => (
                <Typography.Text type={value ? "secondary" : undefined} ellipsis={{ tooltip: value || undefined }}>
                    {value || "—"}
                </Typography.Text>
            ),
        },
        { title: "IP", dataIndex: "ip", width: 140, render: (value) => value || "—" },
        { title: "时间", dataIndex: "createdAt", width: 180, render: (value: string) => formatTime(value) },
    ];

    const riskColumns: ColumnsType<AdminRiskEvent> = [
        {
            title: "类型",
            dataIndex: "type",
            width: 120,
            render: (value: string) => RISK_TYPE_LABEL[value] || value || "—",
        },
        { title: "手机号", dataIndex: "phoneMasked", width: 130, render: (value) => value || "—" },
        {
            title: "场景",
            dataIndex: "scene",
            width: 100,
            render: (value: string) => SMS_SCENE_LABEL[value] || value || "—",
        },
        { title: "IP", dataIndex: "ip", width: 140, render: (value) => value || "—" },
        {
            title: "详情",
            dataIndex: "detail",
            ellipsis: true,
            render: (value: string) => (
                <Typography.Text ellipsis={{ tooltip: value || undefined }}>{value || "—"}</Typography.Text>
            ),
        },
        { title: "时间", dataIndex: "createdAt", width: 180, render: (value: string) => formatTime(value) },
    ];

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" wrap gap={12}>
                        <Segmented
                            value={tab}
                            onChange={(value) => {
                                setTab(value as "login" | "risk");
                                setPage(1);
                            }}
                            options={[
                                { label: "登录日志", value: "login" },
                                { label: "风控事件", value: "risk" },
                            ]}
                        />
                        <Button icon={<ReloadOutlined />} onClick={() => void loadLogs()} loading={loading}>
                            刷新
                        </Button>
                    </Flex>
                </Card>
                <Card variant="borderless" title={tab === "login" ? "安全日志" : "风控事件"}>
                    {tab === "login" ? (
                        <Table<AdminLoginLog>
                            rowKey="id"
                            size="middle"
                            loading={loading}
                            columns={loginColumns}
                            dataSource={loginRows}
                            scroll={{ x: 900 }}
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
                    ) : (
                        <Table<AdminRiskEvent>
                            rowKey="id"
                            size="middle"
                            loading={loading}
                            columns={riskColumns}
                            dataSource={riskRows}
                            scroll={{ x: 900 }}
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
                    )}
                </Card>
            </Flex>
        </main>
    );
}