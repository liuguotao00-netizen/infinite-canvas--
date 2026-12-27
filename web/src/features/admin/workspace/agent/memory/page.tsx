import { useEffect, useState } from "react";
import { Alert, Button, Input, Space, Table, Tag, Typography, type TableColumnsType } from "antd";
import { useQuery } from "@tanstack/react-query";
import { RefreshCw, Search } from "lucide-react";

import { fetchAdminAgentMemoryDocuments, type AdminAgentMemoryDocument } from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

const MODE_LABELS: Record<string, string> = { auto: "自动记忆", review: "写入前确认", off: "已关闭" };
const SECTION_LABELS: Record<string, string> = { user: "关于用户", notes: "工作笔记" };

export default function AdminAgentMemoryPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const [userIdInput, setUserIdInput] = useState("");
    const [userId, setUserId] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);

    useEffect(() => {
        if (!token) return;
        const trimmed = userIdInput.trim();
        const timer = window.setTimeout(() => {
            setUserId((prev) => {
                if (prev !== trimmed) setPage(1);
                return trimmed;
            });
        }, 300);
        return () => window.clearTimeout(timer);
    }, [userIdInput, token]);

    const query = useQuery({
        queryKey: ["admin", "agent-memory-documents", token, userId, page, pageSize],
        queryFn: ({ signal }) => fetchAdminAgentMemoryDocuments({ userId: userId || undefined, page, pageSize }, signal),
        enabled: Boolean(token),
    });
    const documents = query.data?.documents || [];
    const hasServerTotal = typeof query.data?.total === "number" && Number.isFinite(query.data.total);
    const total = hasServerTotal ? query.data!.total! : documents.length;
    const totalLabel = hasServerTotal || (page === 1 && documents.length < pageSize)
        ? `共 ${total} 个用户`
        : `当前页 ${documents.length} 个用户`;

    const columns: TableColumnsType<AdminAgentMemoryDocument> = [
        { title: "用户 ID", dataIndex: "userId", key: "userId", width: 240, render: (value: string) => <Typography.Text copyable>{value}</Typography.Text> },
        {
            title: "模式", dataIndex: "mode", key: "mode", width: 130,
            render: (mode: string) => <Tag color={mode === "off" ? "default" : mode === "review" ? "gold" : "green"}>{MODE_LABELS[mode] || mode}</Tag>,
        },
        { title: "版本", dataIndex: "revision", key: "revision", width: 80 },
        {
            title: "容量", key: "capacity", width: 150,
            render: (_, record) => `${record.charCount} / ${record.capacity} 字`,
        },
        { title: "条目", key: "entries", width: 80, render: (_, record) => record.entries.length },
        { title: "待确认", dataIndex: "pendingCount", key: "pendingCount", width: 90 },
        { title: "偏好层", key: "profiles", width: 90, render: (_, record) => record.profiles.length },
        {
            title: "更新时间", dataIndex: "updatedAt", key: "updatedAt", width: 190,
            render: (value?: string) => (value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—"),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Space direction="vertical" size={16} className="w-full">
                <div>
                    <Typography.Title level={4} className="!mb-0">记忆管理</Typography.Title>
                    <Typography.Paragraph type="secondary" className="!mb-0">
                        只读查看当前用户的长期记忆与长期偏好，用于客服排查与审计；记忆内容仅属于对应用户，不允许在此修改。
                    </Typography.Paragraph>
                </div>
                <Alert type="info" showIcon title="只读视图" description="页面不提供编辑、删除、审批或撤销能力；用户可在账户中心「Agent 记忆」自行管理。" />
                <Space wrap>
                    <Input
                        allowClear
                        prefix={<Search size={14} />}
                        placeholder="按用户 ID 筛选"
                        aria-label="按用户 ID 筛选记忆"
                        className="!w-[320px]"
                        value={userIdInput}
                        onChange={(event) => setUserIdInput(event.target.value)}
                        onPressEnter={() => {
                            const nextUserId = userIdInput.trim();
                            if (nextUserId !== userId) setPage(1);
                            setUserId(nextUserId);
                        }}
                    />
                    <Button icon={<RefreshCw size={14} />} loading={query.isFetching} onClick={() => void query.refetch()}>刷新</Button>
                    <Typography.Text type="secondary">{totalLabel}</Typography.Text>
                </Space>
                {query.isError ? <Alert type="error" showIcon title="读取用户记忆失败" description={queryErrorMessage(query.error, "读取用户记忆失败")} /> : null}
                <Table<AdminAgentMemoryDocument>
                    rowKey="userId"
                    size="middle"
                    loading={query.isPending || query.isFetching}
                    columns={columns}
                    dataSource={documents}
                    scroll={{ x: 980 }}
                    pagination={{
                        current: page,
                        pageSize,
                        total,
                        showSizeChanger: true,
                        pageSizeOptions: [10, 20, 50, 100],
                        showTotal: () => totalLabel,
                        onChange: (nextPage, nextPageSize) => {
                            if (nextPageSize !== pageSize) {
                                setPageSize(nextPageSize);
                                setPage(1);
                                return;
                            }
                            setPage(nextPage);
                        },
                    }}
                    locale={{ emptyText: "暂无匹配的用户记忆" }}
                    expandable={{
                        expandedRowRender: (record) => (
                            <div className="space-y-4 py-2">
                                <div>
                                    <Typography.Text strong>长期记忆条目</Typography.Text>
                                    {!record.entries.length ? <div className="mt-1 text-xs text-zinc-500">暂无记忆条目</div> : (
                                        <ul className="mt-2 space-y-1">
                                            {record.entries.map((entry) => (
                                                <li key={entry.id} className="flex gap-2 text-sm">
                                                    <Tag className="shrink-0">{SECTION_LABELS[entry.section] || entry.section}</Tag>
                                                    <span className="min-w-0 break-words">{entry.text}</span>
                                                </li>
                                            ))}
                                        </ul>
                                    )}
                                </div>
                                <div>
                                    <Typography.Text strong>长期偏好</Typography.Text>
                                    {!record.profiles.length ? <div className="mt-1 text-xs text-zinc-500">暂无长期偏好</div> : (
                                        <div className="mt-2 space-y-2">
                                            {record.profiles.map((profile) => (
                                                <div key={`${profile.scope}:${profile.canvasId || ""}`} className="rounded-md border border-zinc-200 p-2 dark:border-zinc-800">
                                                    <div className="mb-1 flex items-center gap-2">
                                                        <Tag>{profile.scope === "canvas" ? "画布" : "用户"}</Tag>
                                                        <Typography.Text type="secondary" className="text-xs">版本 v{profile.revision}{profile.canvasId ? ` · 画布 ${profile.canvasId}` : ""}</Typography.Text>
                                                    </div>
                                                    <div className="whitespace-pre-wrap break-words text-sm">{profile.content || "（空）"}</div>
                                                </div>
                                            ))}
                                        </div>
                                    )}
                                </div>
                            </div>
                        ),
                    }}
                />
            </Space>
        </main>
    );
}
