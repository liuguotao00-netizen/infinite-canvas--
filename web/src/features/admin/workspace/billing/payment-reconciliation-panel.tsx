import { queryErrorMessage } from "@/shared/api/client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { Eye } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Card, DatePicker, Descriptions, Drawer, Flex, Select, Tag, Typography } from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useMemo, useState } from "react";

import { PaymentBrandIcon } from "@/features/admin/components/payment-brand-icons";
import {
    fetchAdminPaymentProviders,
    fetchAdminPaymentReconcileItems,
    fetchAdminPaymentReconciliations,
    runAdminPaymentTradeBillReconciliation,
    type AdminPaymentReconcileItem,
    type AdminPaymentReconcileRun,
} from "@/features/admin";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { useUserStore } from "@/shared/stores/use-user-store";

const reconciliationStatus: Record<string, { label: string; color: string }> = {
    completed: { label: "已完成", color: "success" },
    running: { label: "执行中", color: "processing" },
    failed: { label: "失败", color: "error" },
};

const reconciliationResult: Record<string, { label: string; color: string }> = {
    matched: { label: "一致", color: "success" },
    recovered: { label: "已自动补发", color: "blue" },
    closed_order_paid: { label: "关单后支付（已转异常）", color: "warning" },
    local_order_not_found: { label: "本地订单缺失", color: "error" },
    provider_record_missing: { label: "渠道记录缺失", color: "error" },
    amount_mismatch: { label: "金额不一致", color: "error" },
    trade_no_mismatch: { label: "交易号不一致", color: "error" },
    credit_failed: { label: "补发失败", color: "error" },
};

const providerNames: Record<string, string> = {
    "alipay-page-pay": "支付宝电脑网站支付",
    "wechat-native": "微信支付 Native",
    epay: "易支付",
    "xunhupay-aggregate": "虎皮椒聚合支付",
    xunhupay: "虎皮椒聚合支付",
    "zhifufm-pay": "支付FM",
    zhifufm: "支付FM",
};

function providerLabel(id?: string) {
    if (!id) return "-";
    return providerNames[id] || id;
}

export function PaymentReconciliationPanel() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [runProviderFilter, setRunProviderFilter] = useState("all");
    const [runStatusFilter, setRunStatusFilter] = useState("all");
    const [runDates, setRunDates] = useState<[Dayjs | null, Dayjs | null] | null>(null);
    const [billProviderId, setBillProviderId] = useState("");
    const [billDate, setBillDate] = useState(() => dayjs().subtract(1, "day"));
    const [detailRun, setDetailRun] = useState<AdminPaymentReconcileRun | null>(null);
    const [detailResult, setDetailResult] = useState("all");
    const [detailPage, setDetailPage] = useState(1);
    const [detailPageSize, setDetailPageSize] = useState(20);
    const [detailNonce, setDetailNonce] = useState(0);

    const runFilters = useMemo(
        () => ({
            providerId: runProviderFilter === "all" ? undefined : runProviderFilter,
            status: runStatusFilter === "all" ? undefined : runStatusFilter,
            from: runDates?.[0]?.format("YYYY-MM-DD"),
            to: runDates?.[1]?.format("YYYY-MM-DD"),
            page,
            pageSize,
        }),
        [page, pageSize, runDates, runProviderFilter, runStatusFilter],
    );

    const providersQuery = useQuery({
        queryKey: ["admin", "payment-providers", token],
        queryFn: ({ signal }) => fetchAdminPaymentProviders(signal),
        enabled: Boolean(token),
    });

    const runsQuery = useQuery({
        queryKey: ["admin", "payment-reconcile-runs", token, runFilters],
        queryFn: ({ signal }) => fetchAdminPaymentReconciliations(runFilters, signal),
        enabled: Boolean(token),
    });

    const detailQuery = useQuery({
        queryKey: ["admin", "payment-reconcile-items", token, detailRun?.id, detailResult, detailPage, detailPageSize, detailNonce],
        queryFn: ({ signal }) => fetchAdminPaymentReconcileItems(detailRun!.id, detailResult, detailPage, detailPageSize, signal),
        enabled: Boolean(token && detailRun?.id),
    });

    useEffect(() => {
        const runsText = queryErrorMessage(runsQuery.error, "读取对账记录失败");
        if (runsText) message.error(runsText);
    }, [message, runsQuery.error, runsQuery.isError]);

    useEffect(() => {
        const detailText = queryErrorMessage(detailQuery.error, "读取对账明细失败");
        if (detailText) message.error(detailText);
    }, [detailQuery.error, detailQuery.isError, message]);

    const providers = providersQuery.data || [];
    const runs = runsQuery.data?.runs || [];
    const total = runsQuery.data?.total ?? 0;
    const loading = runsQuery.isFetching;
    const activeDetailRun = detailQuery.data?.run || detailRun;
    const detailItems = detailQuery.data?.items || [];
    const detailTotal = detailQuery.data?.total ?? 0;
    const detailLoading = detailQuery.isFetching;

    const loadRuns = () => runsQuery.refetch();

    const openRunDetails = (run: AdminPaymentReconcileRun, result = "all") => {
        if (!token) return;
        setDetailRun(run);
        setDetailResult(result);
        setDetailPage(1);
        setDetailNonce((value) => value + 1);
    };

    const runMutation = useMutation({
        mutationFn: (payload: { providerId: string; billDate: string }) => runAdminPaymentTradeBillReconciliation(payload),
        onSuccess: () => {
            message.success("对账完成");
            setPage(1);
            void queryClient.invalidateQueries({ queryKey: ["admin", "payment-reconcile-runs"] });
        },
        onError: (error) => {
            const text = error instanceof Error ? error.message : "执行对账失败";
            if (text.includes("正在执行")) message.info(text);
            else message.error(text);
        },
    });
    const runningBill = runMutation.isPending;

    const runReconciliation = () => {
        if (!token || !billProviderId) return;
        runMutation.mutate({
            providerId: billProviderId,
            billDate: billDate.format("YYYY-MM-DD"),
        });
    };

    const runColumns: ProColumns<AdminPaymentReconcileRun>[] = [
        { title: "账单日期", dataIndex: "billDate", width: 120 },
        {
            title: "渠道",
            dataIndex: "providerId",
            width: 200,
            render: (_, row) => (
                <Flex align="center" gap={8}>
                    <PaymentBrandIcon pluginId={row.providerId} compact />
                    <span>{providerLabel(row.providerId)}</span>
                </Flex>
            ),
        },
        {
            title: "状态",
            dataIndex: "status",
            width: 110,
            render: (_, row) => {
                const meta = reconciliationStatus[row.status] || { label: row.status, color: "default" };
                return <Tag color={meta.color}>{meta.label}</Tag>;
            },
        },
        { title: "一致", dataIndex: "matchItems", width: 80, align: "right" },
        {
            title: "自动补发",
            dataIndex: "recoveredItems",
            width: 100,
            align: "right",
            render: (value) => <Typography.Text type={value ? "success" : undefined}>{value ?? 0}</Typography.Text>,
        },
        {
            title: "异常",
            dataIndex: "failed",
            width: 80,
            align: "right",
            render: (value) => <Typography.Text type={value ? "danger" : undefined}>{value ?? 0}</Typography.Text>,
        },
        {
            title: "完成时间",
            dataIndex: "completedAt",
            width: 170,
            render: (_, row) =>
                row.completedAt ? (
                    <Typography.Text type="secondary">{dayjs(row.completedAt).format("YYYY-MM-DD HH:mm")}</Typography.Text>
                ) : (
                    "—"
                ),
        },
        {
            title: "明细",
            key: "actions",
            width: 90,
            render: (_, row) => (
                <Button type="link" size="small" icon={<Eye size={14} />} onClick={() => void openRunDetails(row)}>
                    查看
                </Button>
            ),
        },
    ];

    const detailColumns: ProColumns<AdminPaymentReconcileItem>[] = [
        {
            title: "商户订单号",
            dataIndex: "merchantOrderNo",
            width: 220,
            render: (_, row) => <Typography.Text copyable style={{ fontSize: 12 }}>{row.merchantOrderNo}</Typography.Text>,
        },
        {
            title: "渠道交易号",
            dataIndex: "providerTradeNo",
            width: 200,
            render: (_, row) =>
                row.providerTradeNo ? (
                    <Typography.Text copyable style={{ fontSize: 12 }}>
                        {row.providerTradeNo}
                    </Typography.Text>
                ) : (
                    "—"
                ),
        },
        {
            title: "金额",
            width: 120,
            align: "right",
            render: (_, row) =>
                row.amountFen > 0 ? formatCurrencyFen(row.amountFen, row.currency || "CNY") : "—",
        },
        {
            title: "结果",
            dataIndex: "result",
            width: 140,
            render: (_, row) => {
                const meta = reconciliationResult[row.result] || { label: row.result, color: "default" };
                return <Tag color={meta.color}>{meta.label}</Tag>;
            },
        },
        {
            title: "说明",
            dataIndex: "detail",
            ellipsis: true,
            render: (_, row) => row.detail || (row.result === "matched" ? "账单与本地订单一致" : "—"),
        },
    ];

    return (
        <Flex vertical gap={16}>
            <Alert
                type="info"
                showIcon
                title="平台不提供支付退款"
                description="管理端仅提供查单、关单和对账。关单前始终先向渠道查单；对账发现已支付未入账订单时会幂等补发算力。"
            />
            <Card variant="borderless" size="small">
                <Flex wrap gap={12} align="center">
                    <Select
                        style={{ minWidth: 220 }}
                        placeholder="选择支付渠道"
                        value={billProviderId || undefined}
                        onChange={setBillProviderId}
                        options={providers.map((provider) => ({
                            value: provider.id,
                            label: provider.name || provider.id,
                            disabled: !provider.configured,
                        }))}
                    />
                    <DatePicker
                        value={billDate}
                        allowClear={false}
                        disabledDate={(date) => !date.isBefore(dayjs(), "day") || date.isBefore(dayjs().subtract(3, "month"), "day")}
                        onChange={(date) => date && setBillDate(date)}
                    />
                    <Button type="primary" loading={runningBill} disabled={!billProviderId} onClick={() => void runReconciliation()}>
                        执行对账
                    </Button>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        系统每天 10:15 后自动对账昨日账单；也可在此手动重跑最近三个月账单。
                    </Typography.Text>
                </Flex>
            </Card>
            <Card variant="borderless" size="small">
                <Flex wrap gap={12} align="center" style={{ marginBottom: 16 }}>
                    <Select
                        style={{ width: 200 }}
                        value={runProviderFilter}
                        onChange={(value) => {
                            setRunProviderFilter(value);
                            setPage(1);
                        }}
                        options={[{ value: "all", label: "全部支付渠道" }, ...providers.map((p) => ({ value: p.id, label: p.name || p.id }))]}
                    />
                    <Select
                        style={{ width: 140 }}
                        value={runStatusFilter}
                        onChange={(value) => {
                            setRunStatusFilter(value);
                            setPage(1);
                        }}
                        options={[
                            { value: "all", label: "全部状态" },
                            { value: "running", label: "执行中" },
                            { value: "completed", label: "已完成" },
                            { value: "failed", label: "失败" },
                        ]}
                    />
                    <DatePicker.RangePicker
                        value={runDates}
                        onChange={(value) => {
                            setRunDates(value);
                            setPage(1);
                        }}
                        placeholder={["账单开始日期", "账单结束日期"]}
                    />
                    <Button onClick={() => void loadRuns()} loading={loading}>
                        筛选
                    </Button>
                </Flex>
                <ProTable<AdminPaymentReconcileRun>
                    rowKey="id"
                    search={false}
                    options={adminProTableOptions()}
                    loading={loading}
                    columns={runColumns}
                    dataSource={runs}
                    pagination={{
                        current: page,
                        pageSize,
                        total,
                        showSizeChanger: true,
                        onChange: (nextPage, nextPageSize) => {
                            setPage(nextPage);
                            setPageSize(nextPageSize);
                        },
                    }}
                    locale={{ emptyText: "还没有对账记录" }}
                />
            </Card>
            <Drawer
                title={activeDetailRun ? `${providerLabel(activeDetailRun.providerId)} · ${activeDetailRun.billDate} 对账明细` : "对账明细"}
                size={960}
                open={Boolean(detailRun)}
                onClose={() => {
                    setDetailRun(null);
                    setDetailResult("all");
                    setDetailPage(1);
                }}
                destroyOnHidden
            >
                {activeDetailRun ? (
                    <Flex vertical gap={16}>
                        <Descriptions size="small" column={2} bordered>
                            <Descriptions.Item label="执行状态">
                                <Tag color={reconciliationStatus[activeDetailRun.status]?.color}>{reconciliationStatus[activeDetailRun.status]?.label || activeDetailRun.status}</Tag>
                            </Descriptions.Item>
                            <Descriptions.Item label="一致 / 补发 / 异常">
                                {activeDetailRun.matchItems} / {activeDetailRun.recoveredItems} / {activeDetailRun.failed}
                            </Descriptions.Item>
                            <Descriptions.Item label="扫描 / 已支付 / 已关单" span={2}>
                                {activeDetailRun.scanned} / {activeDetailRun.paid} / {activeDetailRun.closed}
                            </Descriptions.Item>
                            {activeDetailRun.error ? (
                                <Descriptions.Item label="失败原因" span={2}>
                                    <Typography.Text type="danger">{activeDetailRun.error}</Typography.Text>
                                </Descriptions.Item>
                            ) : null}
                        </Descriptions>
                        <Select
                            style={{ width: 220 }}
                            value={detailResult}
                            onChange={(value) => {
                                setDetailResult(value);
                                setDetailPage(1);
                                setDetailNonce((current) => current + 1);
                            }}
                            options={[
                                { value: "all", label: "全部结果" },
                                { value: "abnormal", label: "仅异常" },
                                ...Object.entries(reconciliationResult).map(([value, item]) => ({ value, label: item.label })),
                            ]}
                        />
                        <ProTable<AdminPaymentReconcileItem>
                            rowKey="id"
                            search={false}
                            options={adminProTableOptions()}
                            loading={detailLoading}
                            columns={detailColumns}
                            dataSource={detailItems}
                            pagination={{
                                current: detailPage,
                                pageSize: detailPageSize,
                                total: detailTotal,
                                showSizeChanger: true,
                                pageSizeOptions: [20, 50, 100],
                                showTotal: (value) => `共 ${value} 条`,
                                onChange: (nextPage, nextPageSize) => {
                                    setDetailPage(nextPageSize !== detailPageSize ? 1 : nextPage);
                                    setDetailPageSize(nextPageSize);
                                },
                            }}
                            scroll={{ x: 900 }}
                            locale={{
                                emptyText: activeDetailRun.status === "failed" ? "本次对账未生成明细" : "账单没有交易记录",
                            }}
                        />
                    </Flex>
                ) : null}
            </Drawer>
        </Flex>
    );
}