import { Eye, RefreshCw } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, DatePicker, Descriptions, Drawer, Flex, Form, Input, Modal, Select, Space, Tag, Typography } from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useMemo, useState } from "react";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import {
    fetchAdminPaymentAnomalies,
    fetchAdminPaymentAnomaly,
    resolveAdminPaymentAnomaly,
    type AdminPaymentAnomaly,
    type AdminPaymentAnomalyResolvePayload,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { useUserStore } from "@/shared/stores/use-user-store";

const statusMeta: Record<string, { label: string; color: string }> = {
    open: { label: "待处理", color: "error" },
    resolved: { label: "已处理", color: "success" },
    ignored: { label: "已忽略", color: "default" },
};

const resolutionMeta: Record<string, string> = {
    manual_refund: "人工退款",
    waived: "放弃处理",
    other: "其他",
};

const kindMeta: Record<string, string> = {
    closed_order_paid: "关单后收到支付",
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

type ResolveFormValues = {
    status: "resolved" | "ignored";
    resolution: "manual_refund" | "waived" | "other";
    resolutionNote: string;
    externalRefundNo?: string;
};

export function PaymentAnomaliesPanel() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [status, setStatus] = useState("all");
    const [providerId, setProviderId] = useState("");
    const [orderId, setOrderId] = useState("");
    const [dates, setDates] = useState<[Dayjs | null, Dayjs | null] | null>(null);
    const [detailId, setDetailId] = useState("");
    const [resolving, setResolving] = useState<AdminPaymentAnomaly | null>(null);
    const [resolveForm] = Form.useForm<ResolveFormValues>();
    const resolveStatus = Form.useWatch("status", resolveForm);

    const filters = useMemo(
        () => ({
            status: status === "all" ? undefined : status,
            providerId: providerId.trim() || undefined,
            orderId: orderId.trim() || undefined,
            from: dates?.[0]?.format("YYYY-MM-DD"),
            to: dates?.[1]?.format("YYYY-MM-DD"),
            page,
            pageSize,
        }),
        [dates, orderId, page, pageSize, providerId, status],
    );

    const query = useQuery({
        queryKey: ["admin", "payment-anomalies", token, filters],
        queryFn: ({ signal }) => fetchAdminPaymentAnomalies(filters, signal),
        enabled: Boolean(token),
    });
    const detailQuery = useQuery({
        queryKey: ["admin", "payment-anomalies", "detail", token, detailId],
        queryFn: ({ signal }) => fetchAdminPaymentAnomaly(detailId, signal),
        enabled: Boolean(token && detailId),
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取支付异常失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const resolveMutation = useMutation({
        mutationFn: ({ id, payload }: { id: string; payload: AdminPaymentAnomalyResolvePayload }) => resolveAdminPaymentAnomaly(id, payload),
        onSuccess: async (saved: AdminPaymentAnomaly) => {
            message.success("支付异常已处理");
            setResolving(null);
            resolveForm.resetFields();
            await queryClient.invalidateQueries({ queryKey: ["admin", "payment-anomalies"] });
            if (saved?.id) queryClient.setQueryData(["admin", "payment-anomalies", "detail", token, saved.id], saved);
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "处理失败"),
    });

    const openResolve = (record: AdminPaymentAnomaly, mode: "resolved" | "ignored" = "resolved") => {
        setResolving(record);
        resolveForm.setFieldsValue({ status: mode, resolution: mode === "ignored" ? "waived" : "manual_refund", resolutionNote: "", externalRefundNo: "" });
    };

    const submitResolve = async () => {
        if (!resolving) return;
        try {
            const values = await resolveForm.validateFields();
            resolveMutation.mutate({
                id: resolving.id,
                payload: {
                    status: values.status,
                    resolution: values.resolution,
                    resolutionNote: values.resolutionNote.trim(),
                    externalRefundNo: values.externalRefundNo?.trim() || undefined,
                },
            });
        } catch {
            /* 表单校验失败已展示字段错误 */
        }
    };

    const columns: ProColumns<AdminPaymentAnomaly>[] = [
        { title: "创建时间", dataIndex: "createdAt", width: 160, render: (_, row) => (row.createdAt ? dayjs(row.createdAt).format("YYYY-MM-DD HH:mm") : "-") },
        { title: "类型", dataIndex: "kind", width: 160, render: (_, row) => kindMeta[row.kind] || row.kind },
        { title: "渠道", dataIndex: "providerId", width: 180, render: (_, row) => providerLabel(row.providerId) },
        {
            title: "商户订单号",
            dataIndex: "orderId",
            width: 210,
            render: (_, row) => (
                <Typography.Text copyable style={{ fontSize: 12 }}>
                    {row.orderId}
                </Typography.Text>
            ),
        },
        {
            title: "渠道交易号",
            dataIndex: "providerTradeNo",
            width: 180,
            render: (_, row) => row.providerTradeNo || "—",
        },
        {
            title: "金额",
            dataIndex: "amountFen",
            width: 120,
            align: "right",
            render: (_, row) => formatCurrencyFen(row.amountFen ?? 0, row.currency),
        },
        {
            title: "状态",
            dataIndex: "status",
            width: 100,
            render: (_, row) => {
                const meta = statusMeta[row.status] || { label: row.status, color: "default" };
                return <Tag color={meta.color}>{meta.label}</Tag>;
            },
        },
        {
            title: "处理结果",
            dataIndex: "resolution",
            width: 180,
            render: (_, row) =>
                row.resolution ? (
                    <span>
                        {resolutionMeta[row.resolution] || row.resolution}
                        {row.externalRefundNo ? ` · ${row.externalRefundNo}` : ""}
                    </span>
                ) : (
                    "—"
                ),
        },
        {
            title: "操作",
            key: "actions",
            width: 200,
            fixed: "right",
            render: (_, row) => (
                <Space size={4}>
                    <Button size="small" type="link" icon={<Eye size={14} />} onClick={() => setDetailId(row.id)}>
                        详情
                    </Button>
                    {row.status === "open" ? (
                        <>
                            <Button size="small" type="link" onClick={() => openResolve(row, "resolved")}>
                                处理
                            </Button>
                            <Button size="small" type="link" onClick={() => openResolve(row, "ignored")}>
                                忽略
                            </Button>
                        </>
                    ) : null}
                </Space>
            ),
        },
    ];

    const detail = detailQuery.data || null;

    return (
        <Flex vertical gap={16}>
            <Alert
                type="warning"
                showIcon
                title="支付异常需要人工处理"
                description="平台不提供网关自动原路退款。请在线下核实并完成退款后登记处理结果、必填备注与可选外部退款流水号；处理结果会写入审计。"
            />
            <Flex wrap gap={12} align="center">
                <Select
                    style={{ width: 140 }}
                    value={status}
                    onChange={(value) => {
                        setStatus(value);
                        setPage(1);
                    }}
                    options={[
                        { value: "all", label: "全部状态" },
                        { value: "open", label: "待处理" },
                        { value: "resolved", label: "已处理" },
                        { value: "ignored", label: "已忽略" },
                    ]}
                />
                <Input allowClear style={{ width: 180 }} placeholder="支付渠道 ID" value={providerId} onChange={(event) => { setProviderId(event.target.value); setPage(1); }} />
                <Input allowClear style={{ width: 240 }} placeholder="商户订单号" value={orderId} onChange={(event) => { setOrderId(event.target.value); setPage(1); }} />
                <DatePicker.RangePicker
                    value={dates}
                    onChange={(value) => {
                        setDates(value);
                        setPage(1);
                    }}
                    placeholder={["开始日期", "结束日期"]}
                />
                <Button icon={<RefreshCw size={14} />} loading={query.isFetching} onClick={() => void query.refetch()}>
                    刷新
                </Button>
            </Flex>
            <ProTable<AdminPaymentAnomaly>
                rowKey="id"
                search={false}
                options={adminProTableOptions()}
                loading={query.isFetching}
                columns={columns}
                dataSource={query.data?.items || []}
                scroll={{ x: 1300 }}
                pagination={{
                    current: page,
                    pageSize,
                    total: query.data?.total ?? 0,
                    showSizeChanger: true,
                    showTotal: (value) => `共 ${value} 条`,
                    onChange: (nextPage, nextPageSize) => {
                        setPage(nextPageSize !== pageSize ? 1 : nextPage);
                        setPageSize(nextPageSize);
                    },
                }}
                locale={{ emptyText: "暂无支付异常" }}
            />
            <Drawer title="支付异常详情" size={620} open={Boolean(detailId)} onClose={() => setDetailId("")} destroyOnHidden>
                {detailQuery.isLoading ? (
                    <Typography.Text type="secondary">加载中…</Typography.Text>
                ) : detailQuery.isError ? (
                    <Typography.Text type="danger">{queryErrorMessage(detailQuery.error, "读取详情失败")}</Typography.Text>
                ) : detail ? (
                    <Flex vertical gap={16}>
                        <Descriptions column={1} size="small" bordered>
                            <Descriptions.Item label="异常类型">{kindMeta[detail.kind] || detail.kind}</Descriptions.Item>
                            <Descriptions.Item label="状态">{(statusMeta[detail.status] || { label: detail.status }).label}</Descriptions.Item>
                            <Descriptions.Item label="渠道">{providerLabel(detail.providerId)}</Descriptions.Item>
                            <Descriptions.Item label="配置版本">{detail.configId || "—"}</Descriptions.Item>
                            <Descriptions.Item label="商户订单号">
                                <Typography.Text copyable>{detail.orderId}</Typography.Text>
                            </Descriptions.Item>
                            <Descriptions.Item label="渠道交易号">{detail.providerTradeNo || "—"}</Descriptions.Item>
                            <Descriptions.Item label="金额">{formatCurrencyFen(detail.amountFen ?? 0, detail.currency)}</Descriptions.Item>
                            <Descriptions.Item label="处理结果">{detail.resolution ? resolutionMeta[detail.resolution] || detail.resolution : "—"}</Descriptions.Item>
                            <Descriptions.Item label="外部退款凭证">{detail.externalRefundNo || "—"}</Descriptions.Item>
                            <Descriptions.Item label="处理备注">{detail.resolutionNote || "—"}</Descriptions.Item>
                            <Descriptions.Item label="处理人">{detail.resolvedBy || "—"}</Descriptions.Item>
                            <Descriptions.Item label="处理时间">{detail.resolvedAt ? dayjs(detail.resolvedAt).format("YYYY-MM-DD HH:mm:ss") : "—"}</Descriptions.Item>
                            <Descriptions.Item label="创建时间">{detail.createdAt ? dayjs(detail.createdAt).format("YYYY-MM-DD HH:mm:ss") : "—"}</Descriptions.Item>
                        </Descriptions>
                        {detail.status === "open" ? (
                            <Space>
                                <Button type="primary" onClick={() => openResolve(detail, "resolved")}>
                                    处理
                                </Button>
                                <Button onClick={() => openResolve(detail, "ignored")}>
                                    忽略
                                </Button>
                            </Space>
                        ) : null}
                    </Flex>
                ) : null}
            </Drawer>
            <Modal
                title={resolving ? `处理支付异常 · ${resolving.orderId}` : "处理支付异常"}
                open={Boolean(resolving)}
                onCancel={() => {
                    setResolving(null);
                    resolveForm.resetFields();
                }}
                onOk={() => void submitResolve()}
                okText="提交处理结果"
                cancelText="取消"
                confirmLoading={resolveMutation.isPending}
                destroyOnHidden
            >
                <Form form={resolveForm} layout="vertical" requiredMark>
                    <Form.Item name="status" label="处理状态" rules={[{ required: true, message: "请选择处理状态" }]}>
                        <Select
                            options={[
                                { value: "resolved", label: "已处理（resolved）" },
                                { value: "ignored", label: "已忽略（ignored）" },
                            ]}
                        />
                    </Form.Item>
                    <Form.Item name="resolution" label="处理方式" rules={[{ required: true, message: "请选择处理方式" }]}>
                        <Select
                            options={[
                                { value: "manual_refund", label: "人工退款（manual_refund）" },
                                { value: "waived", label: "放弃处理（waived）" },
                                { value: "other", label: "其他（other）" },
                            ]}
                        />
                    </Form.Item>
                    <Form.Item
                        name="externalRefundNo"
                        label="外部退款凭证号"
                        extra={resolveStatus === "resolved" ? "人工退款可选填写外部退款流水号/凭证号" : "可选"}
                    >
                        <Input maxLength={128} placeholder="例如支付宝退款流水号" />
                    </Form.Item>
                    <Form.Item name="resolutionNote" label="处理备注" rules={[{ required: true, whitespace: true, message: "请填写处理备注" }]}>
                        <Input.TextArea rows={3} maxLength={500} showCount placeholder="核实情况、退款方式与处理依据" />
                    </Form.Item>
                </Form>
            </Modal>
        </Flex>
    );
}
