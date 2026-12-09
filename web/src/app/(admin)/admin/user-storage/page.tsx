"use client";

import { DeleteOutlined, ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Button, Card, Flex, Input, Select, Space, Typography } from "antd";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import type { AdminStorageObject } from "@/services/api/admin";
import { useAdminUserStorage } from "./use-admin-user-storage";

export default function AdminUserStoragePage() {
    const { items, total, bytes, users, userId, keyword, page, pageSize, isLoading, updateFilters, refresh, confirmDelete, deleting } = useAdminUserStorage();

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
