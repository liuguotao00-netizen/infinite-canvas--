import { queryErrorMessage } from "@/shared/api/client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { RotateCcw, Search } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, AutoComplete, Button, DatePicker, Flex, Input, Select, Space, Tag, Typography } from "antd";
import { useQuery } from "@tanstack/react-query";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useState } from "react";

import { fetchAdminAuditEvents, type AdminAuditEvent, type AdminAuditEventQuery } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

import { AUDIT_TARGET_TYPE_OPTIONS, AuditEventDetailDrawer, formatAuditTargetType } from "./audit-detail-drawer";

const COMMON_AUDIT_ACTION_OPTIONS = [
    { value: "user.save" },
    { value: "user.ban" },
    { value: "user.delete" },
    { value: "user.set_group" },
    { value: "user.credits.adjust" },
    { value: "user.sessions.revoke" },
    { value: "user_group.create" },
    { value: "user_group.update" },
    { value: "user_group.delete" },
    { value: "plugin.availability.update" },
    { value: "plugin.install" },
    { value: "plugin.uninstall" },
    { value: "plugin.protocol.publish" },
    { value: "settings.storage.update" },
    { value: "feature_availability.update" },
    { value: "billing_order.settle_uncertain" },
    { value: "billing_order.refund_uncertain" },
    { value: "billing_order.restore_refunded" },
    { value: "payment_provider.config.update" },
    { value: "payment_anomaly.resolve" },
    { value: "payment_reconciliation.run" },
    { value: "storage_grant.create" },
    { value: "storage_grant.revoke" },
];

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
        { title: "操作", dataIndex: "action", width: 200, render: (_, r) => <Tag>{r.action}</Tag> },
        { title: "摘要", dataIndex: "summary", ellipsis: true },
        {
            title: "对象类型",
            dataIndex: "targetType",
            width: 170,
            render: (_, r) => formatAuditTargetType(r.targetType),
        },
        { title: "对象 ID", dataIndex: "targetId", width: 170, ellipsis: true },
        { title: "操作者", dataIndex: "actorUserId", width: 160, ellipsis: true },
        {
            title: "时间",
            dataIndex: "createdAt",
            width: 175,
            render: (_, r) => (r.createdAt ? dayjs(r.createdAt).format("YYYY-MM-DD HH:mm:ss") : "-"),
        },
        {
            title: "操作",
            key: "operations",
            width: 90,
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
                        style={{ width: 220 }}
                        allowClear
                        value={draft.action}
                        options={COMMON_AUDIT_ACTION_OPTIONS}
                        placeholder="动作类型（如 user.save）"
                        filterOption={(inputValue, option) =>
                            (option?.value ?? "").toLowerCase().includes(inputValue.trim().toLowerCase())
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
                        style={{ width: 220 }}
                        allowClear
                        placeholder="关键字（操作/摘要/操作者/对象 ID）"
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
                    options={adminProTableOptions(() => void query.refetch())}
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
