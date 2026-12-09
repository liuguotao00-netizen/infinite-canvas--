"use client";

import { DeleteOutlined, ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Card, Col, Flex, Input, Row, Select, Space, Statistic, Tag, Typography } from "antd";
import { useEffect, useState } from "react";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import {
    deleteAdminStorageObjects,
    fetchAdminStorageObjects,
    fetchAdminStorageStats,
    type AdminStorageObject,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const kindOptions = [
    { value: "", label: "全部类型" },
    { value: "image", label: "图片" },
    { value: "video", label: "视频" },
    { value: "audio", label: "音频" },
    { value: "file", label: "文件" },
];

const providerOptions = [
    { value: "", label: "全部厂商" },
    { value: "local", label: "本地" },
    { value: "aliyun", label: "阿里云" },
    { value: "tencent", label: "腾讯云" },
    { value: "qiniu", label: "七牛" },
    { value: "volcengine", label: "火山" },
    { value: "s3", label: "S3" },
];

export default function AdminStorageResourcesPage() {
    const token = useUserStore((state) => state.token);
    const { message, modal } = App.useApp();
    const [items, setItems] = useState<AdminStorageObject[]>([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [keyword, setKeyword] = useState("");
    const [kind, setKind] = useState("");
    const [provider, setProvider] = useState("");
    const [loading, setLoading] = useState(false);
    const [selected, setSelected] = useState<string[]>([]);
    const [stats, setStats] = useState<{ objectCount: number; bytes: number; offload: Record<string, number> } | null>(null);

    const loadStats = async () => {
        if (!token) return;
        try {
            setStats(await fetchAdminStorageStats(token));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取存储统计失败");
        }
    };

    const load = async (next = { keyword, kind, provider, page, pageSize }) => {
        if (!token) return;
        setLoading(true);
        try {
            const res = await fetchAdminStorageObjects(token, next);
            setItems(res.items || []);
            setTotal(res.total || 0);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取存储资源失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
        void loadStats();
    }, [token, kind, provider, page, pageSize]);

    const confirmDelete = (ids: string[]) => {
        modal.confirm({
            title: `删除 ${ids.length} 个资源`,
            content: "仍被画布、素材或任务引用的对象会跳过。无引用的对象会删除索引并尽量删除物理文件。",
            okText: "确认删除",
            okButtonProps: { danger: true },
            onOk: async () => {
                const result = await deleteAdminStorageObjects(token!, ids);
                const blocked = result.blocked?.length || 0;
                message.success(`已删除 ${result.deleted?.length || 0} 个${blocked ? `，${blocked} 个因引用被跳过` : ""}`);
                setSelected([]);
                await load();
                await loadStats();
            },
        });
    };

    const columns: ProColumns<AdminStorageObject>[] = [
        {
            title: "路径",
            dataIndex: "objectKey",
            ellipsis: true,
            render: (_, item) => (
                <div className="min-w-0">
                    <div className="truncate font-medium">{item.objectKey}</div>
                    <div className="truncate text-xs text-stone-500">server:{item.id}</div>
                </div>
            ),
        },
        { title: "用户", dataIndex: "createdBy", width: 140, ellipsis: true },
        {
            title: "类型",
            dataIndex: "kind",
            width: 90,
            render: (_, item) => <Tag>{item.kind || "file"}</Tag>,
        },
        {
            title: "厂商",
            dataIndex: "vendor",
            width: 110,
            render: (_, item) => item.vendor || item.providerId || "-",
        },
        {
            title: "大小",
            dataIndex: "bytes",
            width: 110,
            render: (_, item) => formatStorageBytes(item.bytes || 0),
        },
        { title: "创建时间", dataIndex: "createdAt", width: 180 },
        {
            title: "操作",
            width: 140,
            render: (_, item) => (
                <Space>
                    <Button size="small" href={`/api/files/${item.id}/content`} target="_blank">
                        预览
                    </Button>
                    <Button size="small" danger onClick={() => confirmDelete([item.id])}>
                        删除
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
                        存储资源
                    </Typography.Title>
                    <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
                        全站对象索引。删除前检查业务引用；物理文件按位置快照访问。
                    </Typography.Paragraph>
                </div>
                <Row gutter={16}>
                    <Col xs={12} md={6}>
                        <Statistic title="对象数" value={stats?.objectCount || 0} />
                    </Col>
                    <Col xs={12} md={6}>
                        <Statistic title="占用" value={formatStorageBytes(stats?.bytes || 0)} />
                    </Col>
                    <Col xs={12} md={6}>
                        <Statistic title="补传等待" value={stats?.offload?.pending || 0} />
                    </Col>
                    <Col xs={12} md={6}>
                        <Statistic title="补传失败" value={stats?.offload?.failed || 0} />
                    </Col>
                </Row>
                <Flex wrap gap={12} justify="space-between">
                    <Space wrap>
                        <Select options={kindOptions} value={kind} style={{ width: 140 }} onChange={(value) => { setKind(value); setPage(1); }} />
                        <Select options={providerOptions} value={provider} style={{ width: 140 }} onChange={(value) => { setProvider(value); setPage(1); }} />
                        <Input
                            allowClear
                            prefix={<SearchOutlined />}
                            placeholder="搜索路径 / ID"
                            style={{ width: 240 }}
                            value={keyword}
                            onChange={(event) => setKeyword(event.target.value)}
                            onPressEnter={() => { setPage(1); void load({ keyword, kind, provider, page: 1, pageSize }); }}
                        />
                        <Button icon={<ReloadOutlined />} onClick={() => { void load(); void loadStats(); }}>
                            刷新
                        </Button>
                    </Space>
                    <Button danger icon={<DeleteOutlined />} disabled={selected.length === 0} onClick={() => confirmDelete(selected)}>
                        删除所选
                    </Button>
                </Flex>
                <ProTable<AdminStorageObject>
                    rowKey="id"
                    search={false}
                    options={false}
                    loading={loading}
                    columns={columns}
                    dataSource={items}
                    rowSelection={{ selectedRowKeys: selected, onChange: (keys) => setSelected(keys as string[]) }}
                    pagination={{
                        current: page,
                        pageSize,
                        total,
                        showSizeChanger: true,
                        onChange: (nextPage, nextSize) => {
                            setPage(nextPage);
                            setPageSize(nextSize);
                        },
                    }}
                />
            </Flex>
        </Card>
    );
}