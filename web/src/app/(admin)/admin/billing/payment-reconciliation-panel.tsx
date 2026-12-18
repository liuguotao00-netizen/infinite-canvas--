"use client";

import { EyeOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Alert, App, Button, Card, DatePicker, Descriptions, Drawer, Flex, Select, Space, Tag, Typography } from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { useCallback, useEffect, useMemo, useState } from "react";

import { PaymentBrandIcon } from "@/components/payment-brand-icons";
import {
    fetchAdminPaymentProviders,
    fetchAdminPaymentReconcileItems,
    fetchAdminPaymentReconciliations,
    runAdminPaymentTradeBillReconciliation,
    type AdminPaymentProviderView,
    type AdminPaymentReconcileItem,
    type AdminPaymentReconcileRun,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const reconciliationStatus: Record<string, { label: string; color: string }> = {
    completed: { label: "已完成", color: "success" },
    running: { label: "执行中", color: "processing" },
    failed: { label: "失败", color: "error" },
};

const reconciliationResult: Record<string, { label: string; color: string }> = {
    matched: { label: "一致", color: "success" },
    recovered: { label: "已自动补发", color: "blue" },
    local_order_not_found: { label: "本地订单缺失", color: "error" },
    provider_record_missing: { label: "渠道记录缺失", color: "error" },
    amount_mismatch: { label: "金额不一致", color: "error" },
    trade_no_mismatch: { label: "交易号不一致", color: "error" },
    credit_failed: { label: "补发失败", color: "error" },
};

const providerNames: Record<string, string> = {
    "alipay-page-pay": "支付宝电脑网站支付",
    "wechat-native": "微信支付 Native",
};

function providerLabel(id?: string) {
    if (!id) return "-";
    return providerNames[id] || id;
}

export function PaymentReconciliationPanel() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [providers, setProviders] = useState<AdminPaymentProviderView[]>([]);
    const [runs, setRuns] = useState<AdminPaymentReconcileRun[]>([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [loading, setLoading] = useState(true);
    const [runProviderFilter, setRunProviderFilter] = useState("all");
    const [runStatusFilter, setRunStatusFilter] = useState("all");
    const [runDates, setRunDates] = useState<[Dayjs | null, Dayjs | null] | null>(null);
    const [billProviderId, setBillProviderId] = useState("");
    const [billDate, setBillDate] = useState(() => dayjs().subtract(1, "day"));
    const [runningBill, setRunningBill] = useState(false);
    const [detailRun, setDetailRun] = useState<AdminPaymentReconcileRun | null>(null);
    const [detailItems, setDetailItems] = useState<AdminPaymentReconcileItem[]>([]);
    const [detailResult, setDetailResult] = useState("all");
    const [detailLoading, setDetailLoading] = useState(false);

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

    const loadProviders = useCallback(async () => {
        if (!token) return;
        try {
            setProviders(await fetchAdminPaymentProviders(token));
        } catch {
            setProviders([]);
        }
    }, [token]);

    const loadRuns = useCallback(async () => {
        if (!token) return;
        setLoading(true);
        try {
            const result = await fetchAdminPaymentReconciliations(token, runFilters);
            setRuns(result.runs || []);
            setTotal(result.total ?? 0);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取对账记录失败");
            setRuns([]);
            setTotal(0);
        } finally {
            setLoading(false);
        }
    }, [token, runFilters, message]);

    useEffect(() => {
        void loadProviders();
    }, [loadProviders]);

    useEffect(() => {
        void loadRuns();
    }, [loadRuns]);

    const openRunDetails = async (run: AdminPaymentReconcileRun, result = detailResult) => {
        if (!token) return;
        setDetailRun(run);
        setDetailLoading(true);
        try {
            const response = await fetchAdminPaymentReconcileItems(token, run.id, result);
            setDetailRun(response.run || run);
            setDetailItems(response.items || []);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取对账明细失败");
            setDetailItems([]);
        } finally {
            setDetailLoading(false);
        }
    };

    const runReconciliation = async () => {
        if (!token || !billProviderId) return;
        setRunningBill(true);
        try {
            await runAdminPaymentTradeBillReconciliation(token, {
                providerId: billProviderId,
                billDate: billDate.format("YYYY-MM-DD"),
            });
            message.success("对账完成");
            setPage(1);
            await loadRuns();
        } catch (error) {
            const text = error instanceof Error ? error.message : "执行对账失败";
            if (text.includes("正在执行")) message.info(text);
            else message.error(text);
        } finally {
            setRunningBill(false);
        }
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
            dataIndex: "errorItems",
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
                <Button type="link" size="small" icon={<EyeOutlined />} onClick={() => void openRunDetails(row)}>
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
                row.amountFen != null ? `${row.currency || "CNY"} ${(row.amountFen / 100).toFixed(2)}` : "—",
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
                message="平台不提供支付退款"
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
                    options={false}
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
                title={detailRun ? `${providerLabel(detailRun.providerId)} · ${detailRun.billDate} 对账明细` : "对账明细"}
                width={960}
                open={Boolean(detailRun)}
                onClose={() => {
                    setDetailRun(null);
                    setDetailItems([]);
                    setDetailResult("all");
                }}
                destroyOnHidden
            >
                {detailRun ? (
                    <Flex vertical gap={16}>
                        <Descriptions size="small" column={2} bordered>
                            <Descriptions.Item label="执行状态">
                                <Tag color={reconciliationStatus[detailRun.status]?.color}>{reconciliationStatus[detailRun.status]?.label || detailRun.status}</Tag>
                            </Descriptions.Item>
                            <Descriptions.Item label="一致 / 补发 / 异常">
                                {detailRun.matchItems} / {detailRun.recoveredItems} / {detailRun.errorItems}
                            </Descriptions.Item>
                            {detailRun.error ? (
                                <Descriptions.Item label="失败原因" span={2}>
                                    <Typography.Text type="danger">{detailRun.error}</Typography.Text>
                                </Descriptions.Item>
                            ) : null}
                        </Descriptions>
                        <Select
                            style={{ width: 220 }}
                            value={detailResult}
                            onChange={(value) => {
                                setDetailResult(value);
                                void openRunDetails(detailRun, value);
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
                            options={false}
                            loading={detailLoading}
                            columns={detailColumns}
                            dataSource={detailItems}
                            pagination={false}
                            scroll={{ x: 900 }}
                            locale={{
                                emptyText: detailRun.status === "failed" ? "本次对账未生成明细" : "账单没有交易记录",
                            }}
                        />
                    </Flex>
                ) : null}
            </Drawer>
        </Flex>
    );
}