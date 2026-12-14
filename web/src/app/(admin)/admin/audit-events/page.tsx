"use client";

import { ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Card, Col, Form, Input, Row, Space, Tag, Typography } from "antd";
import dayjs from "dayjs";
import { useEffect, useState } from "react";

import { fetchAdminAuditEvents, type AdminAuditEvent } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

export default function AdminAuditEventsPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [items, setItems] = useState<AdminAuditEvent[]>([]);
    const [keyword, setKeyword] = useState("");
    const [keywordText, setKeywordText] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);

    const load = async (nextKeyword = keyword, nextPage = page, nextPageSize = pageSize) => {
        if (!token) return;
        setLoading(true);
        try {
            const res = await fetchAdminAuditEvents(token, { keyword: nextKeyword, page: nextPage, pageSize: nextPageSize });
            setItems(res.items || []);
            setTotal(res.total || 0);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取审计日志失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token, keyword, page, pageSize]);

    const search = (value: string) => {
        setKeyword(value);
        setPage(1);
    };

    const columns: ProColumns<AdminAuditEvent>[] = [
        { title: "操作", dataIndex: "action", width: 180, render: (_, r) => <Tag>{r.action}</Tag> },
        { title: "摘要", dataIndex: "summary", ellipsis: true },
        { title: "对象类型", dataIndex: "targetType", width: 130 },
        { title: "对象 ID", dataIndex: "targetId", width: 180, ellipsis: true },
        { title: "操作者", dataIndex: "actorUserId", width: 180, ellipsis: true },
        {
            title: "时间",
            dataIndex: "createdAt",
            width: 180,
            render: (_, r) => (r.createdAt ? dayjs(r.createdAt).format("YYYY-MM-DD HH:mm:ss") : "-"),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Space orientation="vertical" size={16} style={{ width: "100%" }}>
                <Card variant="borderless">
                    <Form layout="vertical">
                        <Row gutter={16} align="bottom">
                            <Col flex="360px">
                                <Form.Item label="关键词">
                                    <Input.Search
                                        value={keywordText}
                                        placeholder="搜索操作、摘要或操作者"
                                        allowClear
                                        enterButton={<SearchOutlined />}
                                        onSearch={() => search(keywordText)}
                                        onChange={(event) => setKeywordText(event.target.value)}
                                    />
                                </Form.Item>
                            </Col>
                            <Col flex="none">
                                <Form.Item>
                                    <Space>
                                        <Button
                                            onClick={() => {
                                                setKeywordText("");
                                                search("");
                                            }}
                                        >
                                            重置
                                        </Button>
                                        <Button type="primary" icon={<ReloadOutlined />} onClick={() => search(keywordText)}>
                                            查询
                                        </Button>
                                    </Space>
                                </Form.Item>
                            </Col>
                        </Row>
                    </Form>
                </Card>
                <ProTable<AdminAuditEvent>
                    rowKey="id"
                    loading={loading}
                    dataSource={items}
                    columns={columns}
                    search={false}
                    cardProps={{ variant: "borderless" }}
                    headerTitle={
                        <Space>
                            <Typography.Text strong>审计日志</Typography.Text>
                            <Tag>{total} 条</Tag>
                        </Space>
                    }
                    options={{ density: true, setting: true, reload: () => void load() }}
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
