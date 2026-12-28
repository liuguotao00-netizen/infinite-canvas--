import { Badge, Button, Table, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { Fingerprint } from "lucide-react";

import type { AdminClientDiagnosticSummary } from "@/features/admin";
import { formatLogDateTime, PAGE_SIZES } from "../log-params";

type ClientDiagnosticsTableProps = {
    reports: AdminClientDiagnosticSummary[];
    loading: boolean;
    total: number;
    page: number;
    pageSize: number;
    activeFingerprint: string;
    emptyText: string;
    onPageChange: (page: number, pageSize: number) => void;
    onSelectFingerprint: (fingerprint: string) => void;
    onViewDetail: (report: AdminClientDiagnosticSummary) => void;
};

const EMPTY_CELL = <span className="text-zinc-400 dark:text-zinc-500">—</span>;

export function ClientDiagnosticsTable({
    reports,
    loading,
    total,
    page,
    pageSize,
    activeFingerprint,
    emptyText,
    onPageChange,
    onSelectFingerprint,
    onViewDetail,
}: ClientDiagnosticsTableProps) {
    const columns: ColumnsType<AdminClientDiagnosticSummary> = [
        {
            title: "上报时间",
            dataIndex: "createdAt",
            width: 170,
            render: (value: string) => (
                <span className="whitespace-nowrap font-mono text-xs text-zinc-600 dark:text-zinc-300">
                    {formatLogDateTime(value)}
                </span>
            ),
        },
        {
            title: "用户",
            key: "user",
            width: 150,
            render: (_, record) => {
                const name = record.username || record.userId || "未知用户";
                return (
                    <div className="flex min-w-0 flex-col">
                        <span className="truncate text-zinc-800 dark:text-zinc-200" title={name}>
                            {name}
                        </span>
                        {record.username && record.userId ? (
                            <span className="truncate font-mono text-[11px] text-zinc-400 dark:text-zinc-500" title={record.userId}>
                                {record.userId}
                            </span>
                        ) : null}
                    </div>
                );
            },
        },
        {
            title: "画布 ID",
            dataIndex: "projectId",
            width: 150,
            render: (value: string) =>
                value ? (
                    <Typography.Text copyable className="block max-w-[136px] truncate font-mono text-xs" ellipsis={{ tooltip: value }}>
                        {value}
                    </Typography.Text>
                ) : (
                    EMPTY_CELL
                ),
        },
        {
            title: "路由",
            dataIndex: "route",
            width: 170,
            render: (value: string) =>
                value ? (
                    <Tooltip title={value}>
                        <span className="block max-w-[156px] truncate font-mono text-xs text-zinc-700 dark:text-zinc-300">{value}</span>
                    </Tooltip>
                ) : (
                    EMPTY_CELL
                ),
        },
        {
            title: "摘要",
            dataIndex: "summary",
            ellipsis: true,
            render: (value: string) => (
                <Tooltip title={value || undefined}>
                    <span className="block truncate text-zinc-800 dark:text-zinc-200">{value || "—"}</span>
                </Tooltip>
            ),
        },
        {
            title: "错误数",
            dataIndex: "errorCount",
            width: 88,
            align: "center",
            render: (value: number) => (
                <Tag color={value > 0 ? "error" : "default"} className="!m-0 font-mono">
                    {value}
                </Tag>
            ),
        },
        {
            title: "故障指纹",
            dataIndex: "fingerprint",
            width: 196,
            render: (value: string, record) => {
                if (!value) return EMPTY_CELL;
                const selected = activeFingerprint === value;
                const count = Math.max(1, record.sameFingerprintCount || 1);
                return (
                    <Tooltip title={selected ? "当前已按此指纹筛选，点击取消筛选" : `点击一键按指纹 ${value} 筛选同类报错（近 7 天命中 ${count} 次）`}>
                        <button
                            type="button"
                            onClick={() => onSelectFingerprint(selected ? "" : value)}
                            className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs transition ${
                                selected
                                    ? "border-blue-500 bg-blue-50 text-blue-700 dark:border-blue-400 dark:bg-blue-950/60 dark:text-blue-200"
                                    : "border-zinc-200 bg-zinc-50 text-zinc-700 hover:border-blue-400 hover:text-blue-600 dark:border-zinc-700 dark:bg-zinc-800/80 dark:text-zinc-200 dark:hover:border-blue-400"
                            }`}
                        >
                            <Fingerprint className="size-3 shrink-0" aria-hidden="true" />
                            <span className="font-mono">{value}</span>
                            <Badge
                                count={count}
                                overflowCount={999}
                                color={count > 1 ? "#f59e0b" : "#71717a"}
                                size="small"
                            />
                        </button>
                    </Tooltip>
                );
            },
        },
        {
            title: "操作",
            key: "actions",
            width: 96,
            fixed: "right",
            align: "right",
            render: (_, record) => (
                <Button size="small" onClick={() => onViewDetail(record)}>
                    查看详情
                </Button>
            ),
        },
    ];

    return (
        <Table<AdminClientDiagnosticSummary>
            rowKey="id"
            size="small"
            loading={loading}
            columns={columns}
            dataSource={reports}
            scroll={{ x: 1200 }}
            onRow={(record) => ({
                onClick: (event) => {
                    if ((event.target as HTMLElement).closest("button,a,input,.ant-typography-copy")) return;
                    onViewDetail(record);
                },
                style: { cursor: "pointer" },
            })}
            pagination={{
                current: page,
                pageSize,
                total,
                showSizeChanger: true,
                pageSizeOptions: PAGE_SIZES,
                showTotal: (count) => `共 ${count} 条`,
                onChange: (nextPage, nextSize) => onPageChange(nextSize !== pageSize ? 1 : nextPage, nextSize),
            }}
            locale={{ emptyText }}
        />
    );
}
