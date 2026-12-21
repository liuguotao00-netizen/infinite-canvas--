"use client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Button, Card, Col, DatePicker, Form, Input, Row, Select, Space, Tag, theme, Typography } from "antd";
import dayjs from "dayjs";
import { useEffect, useState } from "react";

import type { AdminCreditLog } from "@/features/admin";
import { billingLogPresentation, creditLogPoolLabels, creditLogTypeLabels, formatMicroCredits } from "@/shared/lib/credit-ledger";
import { useAdminCreditLogs } from "./use-admin-credit-logs";

function formatMicrocredits(value?: number | null) {
    if (value == null || !Number.isFinite(value)) return "-";
    return formatMicroCredits(value);
}

export default function AdminCreditLogsPage() {
    const { token } = theme.useToken();
    const { logs, keyword, date, type, page, pageSize, total, isLoading, searchLogs, setType, changePage, changePageSize, resetFilters, refreshLogs } = useAdminCreditLogs();
    const [keywordText, setKeywordText] = useState(keyword);

    useEffect(() => setKeywordText(keyword), [keyword]);

    const columns: ProColumns<AdminCreditLog>[] = [
        {
            title: "用户",
            dataIndex: "userDisplayName",
            width: 150,
            render: (_, item) => item.userDisplayName || "-",
        },
        {
            title: "用户 ID",
            dataIndex: "userId",
            width: 220,
            render: (_, item) => <Typography.Text copyable>{item.userId}</Typography.Text>,
        },
        {
            title: "类型",
            dataIndex: "type",
            width: 140,
            render: (_, item) => <Tag>{creditLogTypeLabels[item.type] || (item.type === "billing" ? creditLogTypeLabels.billing : item.type) || "-"}</Tag>,
        },
        {
            title: "池",
            dataIndex: "pool",
            width: 90,
            render: (_, item) => (item.pool ? <Tag>{creditLogPoolLabels[item.pool] || item.pool}</Tag> : "-"),
        },
        {
            title: "变动",
            dataIndex: "amount",
            width: 100,
            render: (_, item) =>
                item.type === "billing" ? (
                    <Typography.Text type="secondary">—</Typography.Text>
                ) : (
                    <Typography.Text type={item.amount >= 0 ? "success" : "danger"}>{item.amount}</Typography.Text>
                ),
        },
        {
            title: "算力变动",
            dataIndex: "amountMicrocredits",
            width: 130,
            render: (_, item) => formatMicrocredits(item.amountMicrocredits),
        },
        {
            title: "余额",
            dataIndex: "balance",
            width: 100,
        },
        {
            title: "算力余额",
            dataIndex: "balanceMicrocredits",
            width: 140,
            render: (_, item) => formatMicrocredits(item.balanceMicrocredits),
        },
        {
            title: "备注",
            dataIndex: "note",
            ellipsis: true,
            render: (_, item) => {
                if (item.type === "billing") {
                    const presentation = billingLogPresentation(item);
                    const text = [presentation.summary, presentation.detail, item.model, item.note || item.remark].filter(Boolean).join(" · ");
                    return <Typography.Text type="secondary">{text || "-"}</Typography.Text>;
                }
                return <Typography.Text type="secondary">{item.note || item.remark || "-"}</Typography.Text>;
            },
        },
        {
            title: "创建时间",
            dataIndex: "createdAt",
            width: 180,
            render: (_, item) => <Typography.Text type="secondary">{item.createdAt ? dayjs(item.createdAt).format("YYYY-MM-DD HH:mm:ss") : "-"}</Typography.Text>,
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
                                    <Space.Compact block>
                                        <Input style={{ flex: 1, minWidth: 0 }} value={keywordText} placeholder="搜索用户名、用户 ID、类型、备注或关联 ID" allowClear onPressEnter={() => searchLogs(keywordText)} onChange={(event) => setKeywordText(event.target.value)} />
                                        <DatePicker style={{ width: 46, height: token.controlHeight, padding: 0, cursor: "pointer", background: token.colorPrimary, borderColor: token.colorPrimary }} styles={{ input: { opacity: 0, cursor: "pointer" }, suffix: { position: "absolute", inset: 0, display: "flex", alignItems: "center", justifyContent: "center", marginInlineStart: 0, color: token.colorTextLightSolid } }} value={date ? dayjs(date) : null} format={() => ""} placeholder="" inputReadOnly allowClear={false} title={date || "选择日期"} onChange={(value) => searchLogs(keywordText, value?.format("YYYY-MM-DD") || "")} />
                                    </Space.Compact>
                                </Form.Item>
                            </Col>
                            <Col flex="200px">
                                <Form.Item label="视图">
                                    <Select
                                        allowClear
                                        placeholder="全部"
                                        value={type || undefined}
                                        onChange={(value) => setType(value || "")}
                                        options={[
                                            { value: "income", label: "充值记录" },
                                            { value: "expenses", label: "算力消耗历史" },
                                        ]}
                                    />
                                </Form.Item>
                            </Col>
                            <Col flex="none">
                                <Form.Item>
                                    <Space>
                                        <Button
                                            onClick={() => {
                                                setKeywordText("");
                                                resetFilters();
                                            }}
                                        >
                                            重置
                                        </Button>
                                        <Button type="primary" onClick={() => searchLogs(keywordText)}>
                                            查询
                                        </Button>
                                    </Space>
                                </Form.Item>
                            </Col>
                        </Row>
                    </Form>
                </Card>
                <ProTable<AdminCreditLog>
                    rowKey="id"
                    columns={columns}
                    dataSource={logs}
                    loading={isLoading}
                    search={false}
                    defaultSize="middle"
                    tableLayout="fixed"
                    cardProps={{ variant: "borderless" }}
                    headerTitle={
                        <Space>
                            <Typography.Text strong>算力流水</Typography.Text>
                            <Tag>{total} 条</Tag>
                            <Typography.Text type="secondary">按钱包语义聚合展示，只读不可改删</Typography.Text>
                        </Space>
                    }
                    options={adminProTableOptions(() => void refreshLogs())}
                    toolBarRender={() => []}
                    pagination={{
                        current: page,
                        pageSize,
                        total,
                        showSizeChanger: true,
                        pageSizeOptions: [10, 20, 50, 100],
                        showTotal: (value) => `共 ${value} 条`,
                        onChange: (nextPage, nextPageSize) => (nextPageSize !== pageSize ? changePageSize(nextPageSize) : changePage(nextPage)),
                    }}
                />
            </Space>
        </main>
    );
}
