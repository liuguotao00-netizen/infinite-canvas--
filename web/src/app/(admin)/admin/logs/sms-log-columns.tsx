import { Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";

import type { AdminSmsLog } from "@/services/api/admin";
import type { LogView } from "./log-view";

export const SMS_SCENE_LABEL: Record<string, string> = {
    login: "登录",
    register: "注册",
    reset: "找回密码",
    bind: "换绑手机",
};

export const SMS_PROVIDER_LABEL: Record<string, string> = {
    aliyun: "阿里云",
    tencent: "腾讯云",
};

export const SMS_STATUS_LABEL: Record<string, string> = {
    pending: "发送中",
    sent: "成功",
    failed: "失败",
};

export const SMS_VIEW_OPTION = { value: "sms" as LogView, label: "短信记录" };

export function getSmsLogColumns(formatDateTime: (value: string) => string): ColumnsType<AdminSmsLog> {
    return [
        { title: "手机号", dataIndex: "phoneMasked", width: 140, render: (value: string) => value || "—" },
        { title: "场景", dataIndex: "scene", width: 110, render: (value: string) => SMS_SCENE_LABEL[value] || value || "—" },
        { title: "厂商", dataIndex: "provider", width: 110, render: (value: string) => SMS_PROVIDER_LABEL[value] || value || "—" },
        {
            title: "状态",
            dataIndex: "status",
            width: 100,
            render: (value: string) => <Tag color={value === "sent" ? "success" : value === "failed" ? "error" : "default"}>{SMS_STATUS_LABEL[value] || value || "—"}</Tag>,
        },
        { title: "耗时(ms)", dataIndex: "latencyMs", width: 110, align: "right", render: (value?: number) => (value != null && value > 0 ? value : "—") },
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
        { title: "时间", dataIndex: "createdAt", width: 180, render: (value: string) => formatDateTime(value) },
    ];
}
