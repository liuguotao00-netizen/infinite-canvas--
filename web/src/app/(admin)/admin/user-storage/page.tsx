"use client";

import { DeleteOutlined, GiftOutlined, ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Card, Flex, Input, InputNumber, Select, Space, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import {
    fetchAdminUserStorage,
    grantAdminUserStorage,
    revokeAdminUserStorageGrant,
    type AdminStorageObject,
    type AdminUserStorageGrant,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";
import { useAdminUserStorage } from "./use-admin-user-storage";

export default function AdminUserStoragePage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.token);
    const { items, total, bytes, users, userId, keyword, page, pageSize, isLoading, updateFilters, refresh, confirmDelete, deleting } = useAdminUserStorage();
    const [grantGiB, setGrantGiB] = useState(10);
    const [grantDays, setGrantDays] = useState(30);
    const [grantNote, setGrantNote] = useState("");

    const detailQuery = useQuery({
        queryKey: ["admin", "user-storage-detail", token, userId],
        queryFn: () => fetchAdminUserStorage(token, userId),
        enabled: Boolean(token && userId),
    });

    const grantMutation = useMutation({
        mutationFn: () =>
            grantAdminUserStorage(token, userId, {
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
        mutationFn: (grant: AdminUserStorageGrant) => revokeAdminUserStorageGrant(token, grant.id, "管理员撤销"),
        onSuccess: async () => {
            message.success("已撤销");
            await queryClient.invalidateQueries({ queryKey: ["admin", "user-storage-detail"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "撤销失败"),
    });

    const columns: ProColumns<AdminStorageObject>[] = [
        {
            title: "路径 objectKey",
            dataIndex: "objectKey",
            ellipsis: true,
            copyable: true,
            render: (_, item) => (
                <div className="min-w-0">
                    <div className="truncate font-medium">{item.objectKey}</div>
                    <div className="truncate text-xs text-stone-500">server:{item.id}</div>
                </div>
            ),
        },
        {
            title: "用户",
            dataIndex: "createdBy",
            width: 160,
            ellipsis: true,
        },
        {
            title: "类型",
            dataIndex: "mimeType",
            width: 140,
            ellipsis: true,
        },
        {
            title: "大小",
            dataIndex: "bytes",
            width: 110,
            render: (_, item) => formatStorageBytes(item.bytes || 0),
        },
        {
            title: "创建时间",
            dataIndex: "createdAt",
            width: 180,
        },
        {
            title: "操作",
            width: 220,
            fixed: "right",
            render: (_, item) => (
                <Space size={4} wrap>
                    {item.publicUrl || item.id ? (
                        <Button size="small" href={item.publicUrl || `/api/files/${item.id}/content`} target="_blank">
                            预览
                        </Button>
                    ) : null}
                    <Button size="small" danger icon={<DeleteOutlined />} loading={deleting} onClick={() => confirmDelete(item, "remote")}>
                        删文件
                    </Button>
                    <Button size="small" loading={deleting} onClick={() => confirmDelete(item, "index")}>
                        仅删记录
                    </Button>
                </Space>
            ),
        },
    ];

    return (
        <Card>
            <Flex vertical gap={16}>
                <div>
                    <Typography.Title level={4} style={{ margin: 0 }}>
                        用户存储
                    </Typography.Title>
                    <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
                        按系统云存储索引账本查看占用。路径即上传时的 objectKey（pathPrefix/userId/日期/id 扩展名），与桶内路径一致。
                    </Typography.Paragraph>
                </div>
                <Flex wrap gap={12} align="center" justify="space-between">
                    <Space wrap>
                        <Select
                            allowClear
                            showSearch
                            optionFilterProp="label"
                            placeholder="筛选用户"
                            style={{ width: 220 }}
                            value={userId || undefined}
                            options={users.map((user) => ({ label: `${user.username || user.id} (${user.id})`, value: user.id }))}
                            onChange={(value) => updateFilters({ userId: value || "" })}
                        />
                        <Input
                            allowClear
                            placeholder="搜索路径 / ID / 类型"
                            style={{ width: 260 }}
                            value={keyword}
                            onChange={(event) => updateFilters({ keyword: event.target.value })}
                            onPressEnter={(event) => updateFilters({ keyword: (event.target as HTMLInputElement).value })}
                            prefix={<SearchOutlined />}
                        />
                        <Button icon={<ReloadOutlined />} onClick={() => void refresh()}>
                            刷新
                        </Button>
                    </Space>
                    <Typography.Text>
                        当前筛选已用容量：<Typography.Text strong>{formatStorageBytes(bytes)}</Typography.Text>
                    </Typography.Text>
                </Flex>
                {userId ? (
                    <Card size="small" title="账号扩容赠送" loading={detailQuery.isLoading}>
                        <Flex wrap gap={12} align="end" className="mb-3">
                            <div>
                                <div className="mb-1 text-xs text-stone-500">容量 (GiB)</div>
                                <InputNumber min={1} max={100000} value={grantGiB} onChange={(v) => setGrantGiB(Number(v) || 1)} />
                            </div>
                            <div>
                                <div className="mb-1 text-xs text-stone-500">有效天数（0=永久）</div>
                                <InputNumber min={0} max={3650} value={grantDays} onChange={(v) => setGrantDays(Number(v) || 0)} />
                            </div>
                            <div className="min-w-[200px] flex-1">
                                <div className="mb-1 text-xs text-stone-500">备注</div>
                                <Input value={grantNote} onChange={(e) => setGrantNote(e.target.value)} placeholder="可选" />
                            </div>
                            <Button type="primary" icon={<GiftOutlined />} loading={grantMutation.isPending} onClick={() => grantMutation.mutate()}>
                                赠送
                            </Button>
                        </Flex>
                        <Space orientation="vertical" className="w-full" size={8}>
                            {(detailQuery.data?.grants || []).map((grant) => (
                                <Flex key={grant.id} justify="space-between" align="center" className="rounded border border-stone-200 px-3 py-2 dark:border-stone-700">
                                    <div className="text-sm">
                                        <div className="font-medium">
                                            {formatStorageBytes(grant.bytes)} · {grant.durationDays > 0 ? `${grant.durationDays} 天` : "永久"}
                                            {grant.revokedAt ? <Typography.Text type="danger">（已撤销）</Typography.Text> : null}
                                        </div>
                                        <div className="text-xs text-stone-500">
                                            {grant.source} · {grant.createdAt}
                                            {grant.expiresAt ? ` · 到期 ${grant.expiresAt}` : ""}
                                        </div>
                                    </div>
                                    {!grant.revokedAt ? (
                                        <Button size="small" danger loading={revokeMutation.isPending} onClick={() => revokeMutation.mutate(grant)}>
                                            撤销
                                        </Button>
                                    ) : null}
                                </Flex>
                            ))}
                        </Space>
                    </Card>
                ) : null}
                <ProTable<AdminStorageObject>
                    rowKey="id"
                    search={false}
                    options={false}
                    loading={isLoading}
                    columns={columns}
                    dataSource={items}
                    scroll={{ x: 1100 }}
                    pagination={{
                        current: page,
                        pageSize,
                        total,
                        showSizeChanger: true,
                        onChange: (nextPage, nextSize) => updateFilters({ page: nextPage, pageSize: nextSize }),
                    }}
                />
            </Flex>
        </Card>
    );
}
