import { Plus, RefreshCw } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, DatePicker, Drawer, Form, Input, InputNumber, Select, Space, Switch, Tag, Tooltip } from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useState } from "react";

import { formatCurrencyFen } from "@/shared/lib/currency";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { isAbortError } from "@/shared/api/client";
import {
    deleteAdminTopupProduct,
    fetchAdminTopupProducts,
    fetchMembershipSales,
    saveAdminTopupProduct,
    saveStorageSales,
    type AdminTopupProduct,
    type TopupProductKind,
    type TopupSaleStrategy,
} from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

const GIB = 1 << 30;
const MICRO = 1_000_000;

type FormValues = {
    name: string;
    description?: string;
    currency: string;
    amountYuan: number;
    credits?: number;
    storageGiB?: number;
    storageDurationMode?: "days" | "permanent";
    storageDurationDays?: number;
    saleStrategy: TopupSaleStrategy;
    periodDays?: number;
    periodPurchaseLimit?: number;
    stockTotal?: number;
    saleStartAt?: Dayjs;
    saleEndAt?: Dayjs;
    sortOrder: number;
    enabled: boolean;
};

const strategyLabel: Record<string, string> = {
    unlimited: "不限量",
    periodic: "周期性",
    inventory: "库存性",
    timed: "限时性",
};

const saleStatusLabel: Record<string, { color: string; text: string }> = {
    on_sale: { color: "success", text: "销售中" },
    upcoming: { color: "processing", text: "待发售" },
    ended: { color: "default", text: "已结束" },
    sold_out: { color: "warning", text: "已售罄" },
    disabled: { color: "default", text: "已停用" },
};

function toRequest(kind: TopupProductKind, values: FormValues, id?: string): Partial<AdminTopupProduct> {
    const storage = kind === "storage";
    return {
        id,
        name: values.name.trim(),
        description: values.description?.trim() || "",
        kind,
        currency: values.currency,
        amountFen: Math.round(values.amountYuan * 100),
        creditsMicrocredits: storage ? 0 : Math.round((values.credits || 0) * MICRO),
        storageBytes: storage ? Math.round(values.storageGiB || 0) * GIB : 0,
        storageDurationDays: storage && values.storageDurationMode === "days" ? values.storageDurationDays || 0 : 0,
        saleStrategy: values.saleStrategy,
        periodDays: values.saleStrategy === "periodic" ? values.periodDays : 0,
        periodPurchaseLimit: values.saleStrategy === "periodic" ? values.periodPurchaseLimit : 0,
        stockTotal: values.saleStrategy === "inventory" ? values.stockTotal : 0,
        saleStartAt: values.saleStrategy === "timed" && values.saleStartAt ? values.saleStartAt.toISOString() : undefined,
        saleEndAt: values.saleStrategy === "timed" && values.saleEndAt ? values.saleEndAt.toISOString() : undefined,
        sortOrder: values.sortOrder || 0,
        enabled: values.enabled === true,
    };
}

export function TopupProductsPanel({ kind }: { kind: "credits" | "storage" }) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const [editing, setEditing] = useState<AdminTopupProduct | null | undefined>();
    const [form] = Form.useForm<FormValues>();
    const strategy = Form.useWatch("saleStrategy", form);
    const durationMode = Form.useWatch("storageDurationMode", form);
    const currency = Form.useWatch("currency", form);

    const productsQuery = useQuery({
        queryKey: ["admin", "topup-products", token, kind],
        queryFn: ({ signal }) => fetchAdminTopupProducts(kind, signal),
        enabled: Boolean(token),
    });

    const membershipSalesQuery = useQuery({
        queryKey: ["admin", "membership-sales", token],
        queryFn: ({ signal }) => fetchMembershipSales(signal),
        enabled: Boolean(token && kind === "storage"),
    });

    useEffect(() => {
        const error = productsQuery.error || membershipSalesQuery.error;
        if (error && !isAbortError(error)) message.error(error instanceof Error ? error.message : "读取商品失败");
    }, [membershipSalesQuery.error, message, productsQuery.error]);

    const items = productsQuery.data || [];
    const loading = productsQuery.isFetching;
    const storageSalesEnabled = membershipSalesQuery.data?.storageSalesEnabled === true;

    const invalidateProducts = () => {
        void queryClient.invalidateQueries({ queryKey: ["admin", "topup-products"] });
        if (kind === "storage") void queryClient.invalidateQueries({ queryKey: ["admin", "membership-sales"] });
    };

    const saveMutation = useMutation({
        mutationFn: (body: Partial<AdminTopupProduct>) => saveAdminTopupProduct(body),
        onSuccess: () => {
            message.success(editing?.id ? "商品已更新" : "商品已创建");
            setEditing(undefined);
            invalidateProducts();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteAdminTopupProduct(id),
        onSuccess: () => {
            message.success("已删除");
            invalidateProducts();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除失败"),
    });

    const storageSalesMutation = useMutation({
        mutationFn: (value: boolean) => saveStorageSales(value),
        onSuccess: (_result, value) => {
            queryClient.setQueryData(["admin", "membership-sales", token], (previous: { storageSalesEnabled?: boolean } | undefined) =>
                previous ? { ...previous, storageSalesEnabled: value } : previous,
            );
            void queryClient.invalidateQueries({ queryKey: ["admin", "membership-sales"] });
            message.success(value ? "已开放存储销售" : "已关闭存储销售");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "设置销售开关失败"),
    });
    const salesBusy = storageSalesMutation.isPending;

    const open = (product?: AdminTopupProduct) => {
        setEditing(product ?? null);
        if (product) {
            form.setFieldsValue({
                name: product.name,
                description: product.description,
                currency: product.currency || "CNY",
                amountYuan: (product.amountFen || 0) / 100,
                credits: product.creditsMicrocredits / MICRO,
                storageGiB: product.storageBytes ? Math.round(product.storageBytes / GIB) : 10,
                storageDurationMode: product.storageDurationDays ? "days" : "permanent",
                storageDurationDays: product.storageDurationDays || 30,
                saleStrategy: product.saleStrategy || "unlimited",
                periodDays: product.periodDays || 30,
                periodPurchaseLimit: product.periodPurchaseLimit || 1,
                stockTotal: product.stockTotal || 100,
                saleStartAt: product.saleStartAt ? dayjs(product.saleStartAt) : undefined,
                saleEndAt: product.saleEndAt ? dayjs(product.saleEndAt) : undefined,
                sortOrder: product.sortOrder || 0,
                enabled: product.enabled,
            });
        } else {
            form.setFieldsValue({
                name: "",
                description: "",
                currency: "CNY",
                amountYuan: 10,
                credits: 10,
                storageGiB: 10,
                storageDurationMode: "days",
                storageDurationDays: 30,
                saleStrategy: "unlimited",
                periodDays: 30,
                periodPurchaseLimit: 1,
                stockTotal: 100,
                sortOrder: items.length * 10,
                enabled: true,
            });
        }
    };

    const save = async () => {
        if (!token) return;
        const values = await form.validateFields();
        saveMutation.mutate(toRequest(kind, values, editing?.id));
    };

    const remove = (row: AdminTopupProduct) => {
        if (!token) return;
        modal.confirm({
            title: `删除「${row.name}」？`,
            okText: "删除",
            okButtonProps: { danger: true },
            onOk: () => deleteMutation.mutateAsync(row.id),
        });
    };

    const columns: ProColumns<AdminTopupProduct>[] = [
        { title: "商品", dataIndex: "name", render: (_, r) => <div><div>{r.name}</div><div style={{ fontSize: 12, color: "#999" }}>{r.description}</div></div> },
        { title: "售价", width: 120, render: (_, r) => formatCurrencyFen(r.amountFen, r.currency) },
        {
            title: "权益",
            width: 160,
            render: (_, r) =>
                kind === "storage"
                    ? `+${formatStorageBytes(r.storageBytes)} · ${r.storageDurationDays > 0 ? `${r.storageDurationDays} 天` : "永久"}`
                    : `${(r.creditsMicrocredits / MICRO).toLocaleString("zh-CN", { maximumFractionDigits: 6 })} 算力`,
        },
        {
            title: "上架策略",
            width: 180,
            render: (_, r) => {
                const s = r.saleStrategy || "unlimited";
                if (s === "periodic") return `周期 ${r.periodDays} 天 / ${r.periodPurchaseLimit} 次`;
                if (s === "inventory") return `库存 ${r.stockRemaining ?? 0} / ${r.stockTotal ?? 0}`;
                if (s === "timed") return strategyLabel.timed;
                return strategyLabel.unlimited;
            },
        },
        {
            title: "状态",
            width: 100,
            render: (_, r) => {
                const meta = saleStatusLabel[r.saleStatus || (r.enabled ? "on_sale" : "disabled")] || { color: "default", text: r.saleStatus || "-" };
                return <Tag color={meta.color}>{meta.text}</Tag>;
            },
        },
        { title: "排序", dataIndex: "sortOrder", width: 70 },
        {
            title: "操作",
            width: 140,
            render: (_, row) => (
                <Space>
                    <Button type="link" size="small" onClick={() => open(row)}>
                        编辑
                    </Button>
                    <Button type="link" size="small" danger onClick={() => remove(row)}>
                        删除
                    </Button>
                </Space>
            ),
        },
    ];

    return (
        <>
            {kind === "storage" ? (
                <div style={{ display: "flex", flexDirection: "column", gap: 12, marginBottom: 12 }}>
                    <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                        <Switch
                            checked={storageSalesEnabled}
                            loading={salesBusy}
                            onChange={(value) => {
                                if (!token) return;
                                storageSalesMutation.mutate(value);
                            }}
                        />
                        开放存储扩容销售
                    </div>
                    <Alert type="info" showIcon title="关闭后用户充值页不显示存储分段，已创建的订单和已购容量继续履约。" />
                </div>
            ) : null}
            <ProTable<AdminTopupProduct>
                options={false}
                rowKey="id"
                loading={loading}
                dataSource={items}
                columns={columns}
                search={false}
                cardProps={{ variant: "borderless" }}
                pagination={false}
                toolBarRender={() => [
                    <Tooltip key="refresh" title="刷新">
                        <Button
                            icon={<RefreshCw size={14} />}
                            loading={loading}
                            onClick={() => void productsQuery.refetch()}
                            aria-label="刷新商品列表"
                        />
                    </Tooltip>,
                    <Button key="add" type="primary" icon={<Plus size={14} />} onClick={() => open()}>
                        新建商品
                    </Button>,
                ]}
            />
            <Drawer title={editing?.id ? "编辑商品" : "新建商品"} open={editing !== undefined} onClose={() => setEditing(undefined)} size={520} extra={<Button type="primary" onClick={() => void save()}>保存</Button>} destroyOnHidden>
                <Form form={form} layout="vertical">
                    <Form.Item name="name" label="商品名称" rules={[{ required: true }]}>
                        <Input />
                    </Form.Item>
                    <Form.Item name="description" label="商品说明">
                        <Input.TextArea rows={2} />
                    </Form.Item>
                    <Form.Item name="currency" label="售价货币" rules={[{ required: true }]} extra="支付渠道需支持所选货币；国内支付渠道通常只接受人民币。">
                        <Select options={[{ value: "CNY", label: "CNY 人民币" }, { value: "USD", label: "USD 美元" }]} />
                    </Form.Item>
                    <Form.Item name="amountYuan" label={currency === "USD" ? "售价（美元）" : "售价（元）"} rules={[{ required: true }, { type: "number", min: 0.01 }]}>
                        <InputNumber min={0.01} precision={2} style={{ width: "100%" }} />
                    </Form.Item>
                    {kind === "storage" ? (
                        <>
                            <Form.Item name="storageGiB" label="扩容容量（GB）" rules={[{ required: true }]}>
                                <InputNumber min={1} max={100000} precision={0} style={{ width: "100%" }} />
                            </Form.Item>
                            <Form.Item name="storageDurationMode" label="有效期" rules={[{ required: true }]}>
                                <Select options={[{ value: "days", label: "按天数" }, { value: "permanent", label: "永久有效" }]} />
                            </Form.Item>
                            {durationMode === "days" ? (
                                <Form.Item name="storageDurationDays" label="有效天数" extra="从支付确认时起算，常用 30 / 90 / 365 天。" rules={[{ required: true }]}>
                                    <InputNumber min={1} max={3650} precision={0} style={{ width: "100%" }} />
                                </Form.Item>
                            ) : null}
                        </>
                    ) : (
                        <Form.Item name="credits" label="到账算力" rules={[{ required: true }, { type: "number", min: 0.000001 }]}>
                            <InputNumber min={0.000001} max={1_000_000_000} precision={6} style={{ width: "100%" }} />
                        </Form.Item>
                    )}
                    <Form.Item name="saleStrategy" label="上架策略" rules={[{ required: true }]}>
                        <Select
                            options={[
                                { value: "unlimited", label: "不限量（默认）" },
                                { value: "periodic", label: "周期性" },
                                { value: "inventory", label: "库存性" },
                                { value: "timed", label: "限时性" },
                            ]}
                        />
                    </Form.Item>
                    {strategy === "periodic" ? (
                        <>
                            <Form.Item name="periodDays" label="周期天数" rules={[{ required: true }]}>
                                <InputNumber min={1} max={3650} precision={0} style={{ width: "100%" }} />
                            </Form.Item>
                            <Form.Item name="periodPurchaseLimit" label="周期内可购买次数" rules={[{ required: true }]}>
                                <InputNumber min={1} max={100000} precision={0} style={{ width: "100%" }} />
                            </Form.Item>
                        </>
                    ) : null}
                    {strategy === "inventory" ? (
                        <Form.Item name="stockTotal" label="平台总库存" extra="编辑库存时不能低于已售数量；未支付订单会暂时占用库存。" rules={[{ required: true }]}>
                            <InputNumber min={1} precision={0} style={{ width: "100%" }} />
                        </Form.Item>
                    ) : null}
                    {strategy === "timed" ? (
                        <>
                            <Form.Item name="saleStartAt" label="发售时间" rules={[{ required: true }]}>
                                <DatePicker showTime style={{ width: "100%" }} />
                            </Form.Item>
                            <Form.Item name="saleEndAt" label="结束时间" rules={[{ required: true }]}>
                                <DatePicker showTime style={{ width: "100%" }} />
                            </Form.Item>
                        </>
                    ) : null}
                    <Form.Item name="sortOrder" label="排序" rules={[{ required: true }]}>
                        <InputNumber precision={0} style={{ width: "100%" }} />
                    </Form.Item>
                    <Form.Item name="enabled" label="上架销售" valuePropName="checked">
                        <Switch />
                    </Form.Item>
                </Form>
            </Drawer>
        </>
    );
}
