import { queryErrorMessage } from "@/shared/api/client";

import { RefreshCw, RotateCcw, Search } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, AutoComplete, Button, DatePicker, Flex, Input, Select, Space, Tag, Tooltip, Typography } from "antd";
import { useQuery } from "@tanstack/react-query";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useState } from "react";

import { fetchAdminAuditEvents, type AdminAuditEvent, type AdminAuditEventQuery } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

import { AUDIT_TARGET_TYPE_OPTIONS, AuditEventDetailDrawer, formatAuditTargetTypeShort } from "./audit-detail-drawer";
import { AUDIT_ACTION_FILTER_OPTIONS, getAuditActionMeta, shortAuditId, summarizeAuditEventHighlights } from "./audit-event-format";

type AuditFilters = {
    range: [Dayjs | null, Dayjs | null] | null;
    action: string;
    targetType: string;
    actorUserId: string;
    keyword: string;
};

const EMPTY_FILTERS: AuditFilters = {
    range: null,
    action: "",
    targetType: "",
    actorUserId: "",
    keyword: "",
};

function toAuditQueryParams(filters: AuditFilters, page: number, pageSize: number): AdminAuditEventQuery {
    const startAt = filters.range?.[0] ? filters.range[0].toISOString() : undefined;
    const endAt = filters.range?.[1] ? filters.range[1].toISOString() : undefined;
    return {
        startAt,
        endAt,
        action: filters.action.trim() || undefined,
        targetType: filters.targetType.trim() || undefined,
        actorUserId: filters.actorUserId.trim() || undefined,
        keyword: filters.keyword.trim() || undefined,
        page,
        pageSize,
    };
}

export default function AdminAuditEventsPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const [draft, setDraft] = useState<AuditFilters>(EMPTY_FILTERS);
    const [applied, setApplied] = useState<AuditFilters>(EMPTY_FILTERS);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [selectedEvent, setSelectedEvent] = useState<AdminAuditEvent | null>(null);

    const requestParams = toAuditQueryParams(applied, page, pageSize);

    const query = useQuery({
        queryKey: [
            "admin",
            "audit-events",
            token,
            requestParams.startAt ?? "",
            requestParams.endAt ?? "",
            requestParams.action ?? "",
            requestParams.targetType ?? "",
            requestParams.actorUserId ?? "",
            requestParams.keyword ?? "",
            page,
            pageSize,
        ],
        queryFn: ({ signal }) => fetchAdminAuditEvents(requestParams, signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取审计日志失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const items = query.data?.items || [];
    const total = query.data?.total || 0;
    const loading = query.isFetching;

    const applySearch = (next: AuditFilters = draft) => {
        setApplied(next);
        setPage(1);
    };

    const resetFilters = () => {
        setDraft(EMPTY_FILTERS);
        setApplied(EMPTY_FILTERS);
        setPage(1);
    };

    const columns: ProColumns<AdminAuditEvent>[] = [
        {
            title: "发生时间",
            dataIndex: "createdAt",
            width: 170,
            render: (_, r) => (r.createdAt ? dayjs(r.createdAt).format("YYYY-MM-DD HH:mm:ss") : "-"),
        },
        {
            title: "操作者",
            dataIndex: "actorUsername",
            width: 165,
            render: (_, r) => {
                if (!r.actorUserId) return <Typography.Text type="secondary">系统</Typography.Text>;
                return (
                    <Flex vertical gap={2} className="min-w-0">
                        <Typography.Text strong ellipsis={{ tooltip: r.actorUsername || r.actorUserId }}>
                            {r.actorUsername || shortAuditId(r.actorUserId)}
                        </Typography.Text>
                        {r.actorUsername ? (
                            <Typography.Text type="secondary" copyable={{ text: r.actorUserId }} className="!text-xs">
                                {shortAuditId(r.actorUserId)}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                );
            },
        },
        {
            title: "事件",
            dataIndex: "action",
            width: 175,
            render: (_, r) => {
                const meta = getAuditActionMeta(r.action);
                return (
                    <Tooltip title={r.action}>
                        <Tag color={meta.color} className="!m-0">
                            {meta.label}
                        </Tag>
                    </Tooltip>
                );
            },
        },
        {
            title: "操作对象",
            dataIndex: "targetLabel",
            width: 220,
            render: (_, r) => (
                <Flex vertical gap={2} className="min-w-0">
                    <Space size={6} wrap={false} className="min-w-0">
                        <Tag className="!m-0 shrink-0">{formatAuditTargetTypeShort(r.targetType)}</Tag>
                        {r.targetLabel ? (
                            <Typography.Text strong ellipsis={{ tooltip: r.targetLabel }}>
                                {r.targetLabel}
                            </Typography.Text>
                        ) : null}
                    </Space>
                    {r.targetId ? (
                        <Typography.Text type="secondary" copyable={{ text: r.targetId }} className="!text-xs">
                            {shortAuditId(r.targetId)}
                        </Typography.Text>
                    ) : null}
                </Flex>
            ),
        },
        {
            title: "事件详情",
            dataIndex: "summary",
            render: (_, r) => {
                const highlights = summarizeAuditEventHighlights(r);
                return (
                    <Flex vertical gap={2} className="min-w-0">
                        <Typography.Text ellipsis={{ tooltip: r.summary }}>{r.summary || "-"}</Typography.Text>
                        {highlights.length > 0 ? (
                            <Typography.Text type="secondary" className="!text-xs" ellipsis={{ tooltip: highlights.join(" · ") }}>
                                {highlights.join(" · ")}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                );
            },
        },
        {
            title: "查看",
            key: "operations",
            width: 76,
            fixed: "right",
            render: (_, record) => (
                <Button type="link" size="small" onClick={() => setSelectedEvent(record)}>
                    详情
                </Button>
            ),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={12}>
                <Flex wrap gap={10} align="center">
                    <DatePicker.RangePicker
                        showTime
                        allowClear
                        value={draft.range}
                        placeholder={["开始时间", "结束时间"]}
                        onChange={(value) => {
                            const next = { ...draft, range: value as [Dayjs | null, Dayjs | null] | null };
                            setDraft(next);
                            applySearch(next);
                        }}
                    />
                    <AutoComplete
                        aria-label="动作类型"
                        style={{ width: 240 }}
                        allowClear
                        value={draft.action}
                        options={AUDIT_ACTION_FILTER_OPTIONS}
                        placeholder="事件类型（支持中文或英文动作）"
                        filterOption={(inputValue, option) =>
                            (option?.searchText ?? "").includes(inputValue.trim().toLowerCase())
                        }
                        onChange={(value) => setDraft((prev) => ({ ...prev, action: value ?? "" }))}
                        onSelect={(value) => {
                            const next = { ...draft, action: value };
                            setDraft(next);
                            applySearch(next);
                        }}
                    />
                    <Select
                        aria-label="对象类型"
                        style={{ width: 200 }}
                        allowClear
                        showSearch
                        optionFilterProp="label"
                        placeholder="对象类型"
                        value={draft.targetType || undefined}
                        options={AUDIT_TARGET_TYPE_OPTIONS}
                        onChange={(value) => {
                            const next = { ...draft, targetType: value ?? "" };
                            setDraft(next);
                            applySearch(next);
                        }}
                    />
                    <Input
                        style={{ width: 170 }}
                        allowClear
                        placeholder="操作者 ID"
                        value={draft.actorUserId}
                        onChange={(event) => setDraft((prev) => ({ ...prev, actorUserId: event.target.value }))}
                        onPressEnter={() => applySearch()}
                    />
                    <Input
                        style={{ width: 230 }}
                        allowClear
                        placeholder="关键字（操作者/摘要/动作/对象 ID）"
                        value={draft.keyword}
                        onChange={(event) => setDraft((prev) => ({ ...prev, keyword: event.target.value }))}
                        onPressEnter={() => applySearch()}
                    />
                    <Button type="primary" icon={<Search size={14} />} onClick={() => applySearch()}>
                        查询
                    </Button>
                    <Button icon={<RotateCcw size={14} />} onClick={resetFilters}>
                        重置
                    </Button>
                </Flex>

                <ProTable<AdminAuditEvent>
                    rowKey="id"
                    loading={loading}
                    dataSource={items}
                    columns={columns}
                    search={false}
                    scroll={{ x: 1120 }}
                    cardProps={{ variant: "borderless" }}
                    headerTitle={
                        <Space>
                            <Typography.Text strong>审计日志</Typography.Text>
                            <Tag>{total} 条</Tag>
                        </Space>
                    }
                    options={false}
                    toolBarRender={() => [
                        <Tooltip key="refresh" title="刷新">
                            <Button
                                icon={<RefreshCw size={14} />}
                                loading={loading}
                                onClick={() => void query.refetch()}
                                aria-label="刷新审计日志"
                            />
                        </Tooltip>,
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
            </Flex>

            <AuditEventDetailDrawer event={selectedEvent} onClose={() => setSelectedEvent(null)} />
        </main>
    );
}
