"use client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { GiftOutlined, ReloadOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Card, Flex, Input, InputNumber, Select, Tag, Tooltip, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { formatStorageBytes } from "@/shared/lib/storage-format";
import { fetchAdminUserStorage, grantAdminUserStorage, revokeAdminUserStorageGrant, type AdminUserStorageGrant } from "@/features/admin";
import { storageGrantActive, storageGrantSourceLabel } from "@/features/account";
import { useUserStore } from "@/shared/stores/use-user-store";
import { useAdminUserStorage } from "./use-admin-user-storage";

function formatGrantDate(value?: string) {
    if (!value) return "--";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

export default function AdminUserStoragePage() {
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.user?.id ?? "");
    const { users, userId, setUserId, searchUsers } = useAdminUserStorage();
    const [grantGiB, setGrantGiB] = useState(10);
    const [grantDays, setGrantDays] = useState(30);
    const [grantNote, setGrantNote] = useState("");

    const detailQuery = useQuery({
        queryKey: ["admin", "user-storage-detail", token, userId],
        queryFn: ({ signal }) => fetchAdminUserStorage( userId, signal),
        enabled: Boolean(token && userId),
    });

    const grantMutation = useMutation({
        mutationFn: () =>
            grantAdminUserStorage( userId, {
                bytes: grantGiB * (1 << 30),
                durationDays: grantDays,
                note: grantNote,
            }),
        onSuccess: async () => {
            message.success("已赠送存储空间");
            setGrantNote("");
            await queryClient.invalidateQueries({ queryKey: ["admin", "user-storage-detail"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "赠送失败"),
    });

    const revokeMutation = useMutation({
        mutationFn: ({ grant, reason }: { grant: AdminUserStorageGrant; reason: string }) => revokeAdminUserStorageGrant( grant.id, reason),
        onSuccess: async () => {
            message.success("已撤销扩容");
            await queryClient.invalidateQueries({ queryKey: ["admin", "user-storage-detail"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "撤销失败"),
    });

    const revoke = (grant: AdminUserStorageGrant) => {
        let reason = "";
        modal.confirm({
            title: `撤销 ${formatStorageBytes(grant.bytes)} 扩容？`,
            content: (
                <div className="space-y-2">
                    <p className="mb-0 text-sm text-zinc-500">撤销后立即减少该用户的有效容量。如已用超出新容量，将进入宽限期后只读。</p>
                    <Input.TextArea rows={3} maxLength={500} placeholder="撤销原因（必填），例如：线下退款" onChange={(event) => (reason = event.target.value)} />
                </div>
            ),
            okText: "撤销",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: async () => {
                const next = reason.trim();
                if (!next) {
                    message.error("请填写撤销原因");
                    throw new Error("missing reason");
                }
                await revokeMutation.mutateAsync({ grant, reason: next });
            },
        });
    };

    const usage = detailQuery.data?.usage;
    const file = detailQuery.data?.metrics?.file;
    const usedBytes = usage?.usedBytes ?? file?.used ?? 0;
    const totalBytes = usage?.totalBytes ?? file?.limit ?? 0;
    const baseBytes = usage?.baseBytes ?? file?.base ?? 0;
    const grantedBytes = usage?.grantedBytes ?? file?.granted ?? 0;
    const unlimited = usage?.unlimited ?? file?.unlimited;
    const overLimit = usage?.overLimit ?? file?.overLimit;
    const readOnly = usage?.readOnly ?? file?.readOnly;

    const columns: ProColumns<AdminUserStorageGrant>[] = [
        { title: "生效时间", dataIndex: "startsAt", width: 170, render: (_, item) => formatGrantDate(item.startsAt) },
        { title: "来源", key: "source", width: 160, ellipsis: true, render: (_, item) => storageGrantSourceLabel(item) },
        { title: "容量", dataIndex: "bytes", width: 110, align: "right", render: (_, item) => `+${formatStorageBytes(item.bytes)}` },
        {
            title: "有效期",
            key: "duration",
            width: 220,
            render: (_, item) => (item.expiresAt ? `${item.durationDays > 0 ? `${item.durationDays} 天` : "限期"} · ${formatGrantDate(item.expiresAt)} 到期` : "永久有效"),
        },
        {
            title: "状态",
            key: "status",
            width: 100,
            render: (_, item) => (item.revokedAt ? <Tag>已撤销</Tag> : storageGrantActive(item) ? <Tag color="green">生效中</Tag> : <Tag>已到期</Tag>),
        },
        { title: "备注", key: "note", ellipsis: true, render: (_, item) => (item.revokeReason ? `撤销：${item.revokeReason}` : item.note || "--") },
        {
            title: "操作",
            key: "actions",
            width: 90,
            render: (_, item) =>
                !item.revokedAt && storageGrantActive(item) ? (
                    <Button size="small" danger onClick={() => revoke(item)}>
                        撤销
                    </Button>
                ) : null,
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Card variant="borderless">
                <Flex vertical gap={16}>
                <div>
                    <Typography.Title level={4} style={{ margin: 0 }}>
                        用户存储
                    </Typography.Title>
                    <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
                        查看账号文件容量，赠送或撤销扩容。资源清点在存储资源页。
                    </Typography.Paragraph>
                </div>
                <Flex wrap gap={12} align="center">
                    <Select
                        allowClear
                        showSearch
                        filterOption={false}
                        onSearch={searchUsers}
                        placeholder="搜索用户名或 ID"
                        style={{ width: 280 }}
                        value={userId || undefined}
                        options={users.map((user) => ({ label: `${user.username || user.id} (${user.id})`, value: user.id }))}
                        onChange={(value) => setUserId(value || "")}
                    />
                    {userId ? (
                        <Button href={`/admin/storage-resources?userId=${encodeURIComponent(userId)}`}>查看该用户资源</Button>
                    ) : null}
                    <Tooltip title="刷新">
                        <Button icon={<ReloadOutlined />} disabled={!userId} loading={detailQuery.isFetching} onClick={() => void detailQuery.refetch()} aria-label="刷新" />
                    </Tooltip>
                </Flex>
                {userId ? (
                    <Card size="small" title="账号容量" loading={detailQuery.isLoading}>
                        <Flex vertical gap={8}>
                            <Typography.Text>
                                已用 <Typography.Text strong>{formatStorageBytes(usedBytes)}</Typography.Text>
                                {" / "}
                                {unlimited ? "不限" : formatStorageBytes(totalBytes)}
                            </Typography.Text>
                            <Typography.Text type="secondary">
                                基础 {formatStorageBytes(baseBytes)}
                                {grantedBytes > 0 ? ` · 扩容 ${formatStorageBytes(grantedBytes)}` : ""}
                                {readOnly ? " · 只读" : overLimit ? " · 超额宽限期" : ""}
                            </Typography.Text>
                        </Flex>
                    </Card>
                ) : (
                    <Typography.Text type="secondary">先选择用户，再查看用量与扩容记录。</Typography.Text>
                )}
                {userId ? (
                    <Card size="small" title="账号扩容赠送">
                        <Flex wrap gap={12} align="end" className="mb-3">
                            <div>
                                <div className="mb-1 text-xs text-zinc-500">容量（GB）</div>
                                <InputNumber min={1} max={100000} precision={0} value={grantGiB} onChange={(value) => setGrantGiB(Number(value) || 1)} />
                            </div>
                            <div>
                                <div className="mb-1 text-xs text-zinc-500">有效天数（0=永久）</div>
                                <InputNumber min={0} max={3650} precision={0} value={grantDays} onChange={(value) => setGrantDays(Number(value) || 0)} />
                            </div>
                            <div className="min-w-[200px] flex-1">
                                <div className="mb-1 text-xs text-zinc-500">备注</div>
                                <Input value={grantNote} maxLength={500} onChange={(event) => setGrantNote(event.target.value)} placeholder="可选" />
                            </div>
                            <Button type="primary" icon={<GiftOutlined />} loading={grantMutation.isPending} onClick={() => grantMutation.mutate()}>
                                赠送空间
                            </Button>
                        </Flex>
                        <ProTable<AdminUserStorageGrant>
                            rowKey="id"
                            search={false}
                            options={adminProTableOptions()}
                            pagination={false}
                            columns={columns}
                            dataSource={detailQuery.data?.grants || []}
                            scroll={{ x: 980 }}
                        />
                    </Card>
                ) : null}
            </Flex>
            </Card>
        </main>
    );
}
