import { Eye, LogOut, Pencil, Trash2, Zap } from "lucide-react";
import type { ProColumns } from "@ant-design/pro-components";
import { Avatar, Button, Flex, Space, Tag, Tooltip, Typography } from "antd";
import { adminPoolAvailableCredits, adminUserCreditAccount, formatAdminCredits, microToCredits, type AdminCreditPool, type AdminUser, type AdminUserGroup } from "@/features/admin";
import { groupLabel } from "./user-formatters";
import { formatDateTime } from "@/features/admin/lib/format";

/** 管理端用户表格列定义与算力池单元格辅助。 */
function PoolCell({ user, pool }: { user: AdminUser; pool: AdminCreditPool }) {
    const value = adminPoolAvailableCredits(user, pool);
    const account = adminUserCreditAccount(user);
    if (value == null) return <Typography.Text type="secondary">-</Typography.Text>;
    const reservedMicro =
        pool === "image" ? account?.imageReservedMicrocredits : pool === "video" ? account?.videoReservedMicrocredits : account?.reservedMicrocredits;
    const reserved = reservedMicro ? microToCredits(reservedMicro) : 0;
    return (
        <Flex vertical>
            <Typography.Text>{formatAdminCredits(value)}</Typography.Text>
            {reserved > 0 ? (
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    冻结 {formatAdminCredits(reserved)}
                </Typography.Text>
            ) : null}
        </Flex>
    );
}

export function buildAdminUserColumns(input: {
    groups: AdminUserGroup[];
    onDetail: (user: AdminUser) => void;
    onEdit: (user: AdminUser) => void;
    onAdjust: (user: AdminUser) => void;
    onRevoke: (user: AdminUser) => void;
    onDelete: (user: AdminUser) => void;
}): ProColumns<AdminUser>[] {
    const { groups, onDetail, onEdit, onAdjust, onRevoke, onDelete } = input;
        return [
            {
                title: "用户",
                dataIndex: "username",
                width: 240,
                render: (_, item) => {
                    const displayName = item.displayName?.trim();
                    const primaryName = displayName || item.username;
                    const secondaryParts = [
                        displayName && displayName !== item.username ? `@${item.username}` : "",
                        item.phone ? `${item.phone.slice(0, 3)}****${item.phone.slice(-4)}` : item.id,
                    ].filter(Boolean);
                    return (
                        <Flex align="center" gap={10} style={{ minWidth: 0 }}>
                            <Avatar src={item.avatarUrl || undefined}>{(primaryName || "U").slice(0, 1).toUpperCase()}</Avatar>
                            <Flex vertical style={{ minWidth: 0 }}>
                                <Typography.Text strong ellipsis>
                                    {primaryName}
                                </Typography.Text>
                                <Typography.Text type="secondary" ellipsis>
                                    {secondaryParts.join(" · ")}
                                </Typography.Text>
                            </Flex>
                        </Flex>
                    );
                },
            },
            {
                title: "角色",
                dataIndex: "role",
                width: 90,
                render: (_, item) => <Tag color={item.role === "admin" ? "gold" : "default"}>{item.role === "admin" ? "管理员" : "用户"}</Tag>,
            },
            {
                title: "状态",
                dataIndex: "status",
                width: 80,
                render: (_, item) => <Tag color={item.status === "ban" ? "red" : "green"}>{item.status === "ban" ? "禁用" : "正常"}</Tag>,
            },
            {
                title: "基础分组",
                dataIndex: "userGroup",
                width: 110,
                render: (_, item) => <Tag>{groupLabel(item.userGroup, groups)}</Tag>,
            },
            {
                title: "可用算力",
                dataIndex: "generalPool",
                width: 100,
                render: (_, item) => <PoolCell user={item} pool="general" />,
            },
            {
                title: "图片算力",
                dataIndex: "imagePool",
                width: 100,
                render: (_, item) => <PoolCell user={item} pool="image" />,
            },
            {
                title: "视频算力",
                dataIndex: "videoPool",
                width: 100,
                render: (_, item) => <PoolCell user={item} pool="video" />,
            },
            {
                title: "合计",
                dataIndex: "credits",
                width: 90,
                render: (_, item) => {
                    const general = adminPoolAvailableCredits(item, "general");
                    const image = adminPoolAvailableCredits(item, "image");
                    const video = adminPoolAvailableCredits(item, "video");
                    if (general == null && image == null && video == null) {
                        return <Typography.Text type="secondary">-</Typography.Text>;
                    }
                    const totalCredits = (general || 0) + (image || 0) + (video || 0);
                    return <Typography.Text>{formatAdminCredits(totalCredits)}</Typography.Text>;
                },
            },
            {
                title: "最近登录",
                dataIndex: "lastLoginAt",
                width: 170,
                render: (_, item) => <Typography.Text type="secondary">{formatDateTime(item.lastLoginAt)}</Typography.Text>,
            },
            {
                title: "操作",
                key: "actions",
                width: 176,
                fixed: "right",
                render: (_, item) => (
                    <Space size={4}>
                        <Tooltip title="详情">
                            <Button type="text" size="small" aria-label="详情" icon={<Eye size={14} />} onClick={() => onDetail(item)} />
                        </Tooltip>
                        <Tooltip title="编辑">
                            <Button type="text" size="small" aria-label="编辑" icon={<Pencil size={14} />} onClick={() => onEdit(item)} />
                        </Tooltip>
                        <Tooltip title="调整算力">
                            <Button type="text" size="small" aria-label="调整算力" icon={<Zap size={14} />} onClick={() => onAdjust(item)} />
                        </Tooltip>
                        <Tooltip title="强制下线全部设备">
                            <Button type="text" size="small" aria-label="强制下线全部设备" icon={<LogOut size={14} />} onClick={() => onRevoke(item)} />
                        </Tooltip>
                        <Tooltip title="删除">
                            <Button danger type="text" size="small" aria-label="删除用户" icon={<Trash2 size={14} />} onClick={() => onDelete(item)} />
                        </Tooltip>
                    </Space>
                ),
            },    ];
}
