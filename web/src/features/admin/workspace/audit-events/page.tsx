"use client";

import { queryErrorMessage } from "@/shared/api/client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { SearchOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Input, Space, Tag, Typography } from "antd";
import { useQuery } from "@tanstack/react-query";
import dayjs from "dayjs";
import { useEffect, useState } from "react";

import { fetchAdminAuditEvents, type AdminAuditEvent } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

export default function AdminAuditEventsPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const [keyword, setKeyword] = useState("");
    const [keywordText, setKeywordText] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);

    const query = useQuery({
        queryKey: ["admin", "audit-events", token, keyword, page, pageSize],
        queryFn: ({ signal }) => fetchAdminAuditEvents({ keyword, page, pageSize }, signal),
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取审计日志失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const items = query.data?.items || [];
    const total = query.data?.total || 0;
    const loading = query.isFetching;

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
                options={adminProTableOptions(() => void query.refetch())}
                toolBarRender={() => [
                    <Input.Search
                        key="keyword"
                        className="!w-[300px]"
                        value={keywordText}
                        placeholder="搜索操作、摘要或操作者"
                        allowClear
                        enterButton={<SearchOutlined />}
                        onSearch={() => search(keywordText)}
                        onChange={(event) => {
                            setKeywordText(event.target.value);
                            if (!event.target.value && keyword) search("");
                        }}
                    />,
                ]}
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
        </main>
    );
}
