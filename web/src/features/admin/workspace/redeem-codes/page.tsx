import { queryErrorMessage } from "@/shared/api/client";

import { CircleHelp, Plus, RefreshCw } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, DatePicker, Drawer, Form, Input, InputNumber, Modal, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useState } from "react";

import { createAdminRedeemBatch, disableAdminRedeemBatch, fetchAdminRedeemBatches, type AdminRedeemBatch } from "@/features/admin";
import { ADMIN_CAPABILITY_LABELS, formatAdminCapabilityLabel } from "@/features/admin/lib/capability-labels";
import { useUserStore } from "@/shared/stores/use-user-store";

import { formatRedeemCredits, parseRedeemCreditsInput } from "./credits-input";

const capabilityOptions = [
    { label: "不限", value: "all" },
    { label: ADMIN_CAPABILITY_LABELS.image, value: "image" },
    { label: ADMIN_CAPABILITY_LABELS.video, value: "video" },
];

type RedeemFormValues = {
    creditsInput: string;
    count: number;
    note?: string;
    onePerUser?: boolean;
    allowedCapability?: "all" | "image" | "video";
    expiresAt?: Dayjs | null;
};

function OnePerUserSwitch({
    checked,
    onChange,
    description,
}: {
    checked?: boolean;
    onChange?: (checked: boolean) => void;
    description: string;
}) {
    return (
        <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200 bg-zinc-50 px-4 py-3 dark:border-zinc-700 dark:bg-zinc-900/40">
            <div className="min-w-0">
                <div className="text-sm font-medium text-zinc-950 dark:text-zinc-100">限制单账号兑换次数</div>
                <div className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">{description}</div>
            </div>
            <Switch checked={checked} onChange={onChange} />
        </div>
    );
}

function BatchPreview({
    amountMicrocredits,
    count,
    allowedCapability,
    onePerUser,
    expiresAt,
}: {
    amountMicrocredits: number | null;
    count: number;
    allowedCapability: "all" | "image" | "video";
    onePerUser: boolean;
    expiresAt: Dayjs | null;
}) {
    const safeCount = BigInt(Math.max(0, Math.trunc(Number.isFinite(count) ? count : 0)));
    const totalMicrocredits = amountMicrocredits == null ? null : BigInt(amountMicrocredits) * safeCount;
    const rangeLabel = allowedCapability === "all" ? "无限制" : formatAdminCapabilityLabel(allowedCapability, "无限制");
    const cells = [
        { label: "单码算力", value: amountMicrocredits == null ? "—" : formatRedeemCredits(amountMicrocredits) },
        { label: "生成数量", value: `${count || 0} 个` },
        { label: "批次总面值", value: totalMicrocredits == null ? "—" : formatRedeemCredits(totalMicrocredits), highlight: true },
        { label: "可用范围", value: rangeLabel === "不限" ? "无限制" : rangeLabel },
        { label: "账号限兑", value: onePerUser ? "每账号一次" : "不限次数" },
        { label: "有效期", value: expiresAt ? expiresAt.format("YYYY-MM-DD HH:mm") : "永久有效" },
    ];
    return (
        <div className="mt-2 overflow-hidden rounded-xl border border-zinc-200 dark:border-zinc-700">
            <div className="grid grid-cols-3">
                {cells.map((cell, index) => (
                    <div
                        key={cell.label}
                        className={[
                            "px-3 py-3",
                            index < 3 ? "border-b border-zinc-200 dark:border-zinc-700" : "",
                            index % 3 !== 2 ? "border-r border-zinc-200 dark:border-zinc-700" : "",
                            cell.highlight ? "bg-emerald-50 dark:bg-emerald-950/30" : "bg-zinc-50/80 dark:bg-zinc-900/30",
                        ].join(" ")}
                    >
                        <div className="text-xs text-zinc-500 dark:text-zinc-400">{cell.label}</div>
                        <div className={["mt-1 text-base font-semibold tabular-nums", cell.highlight ? "text-emerald-600 dark:text-emerald-400" : "text-zinc-950 dark:text-zinc-100"].join(" ")}>
                            {cell.value}
                        </div>
                    </div>
                ))}
            </div>
        </div>
    );
}

export default function AdminRedeemCodesPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const [creating, setCreating] = useState(false);
    const [createdCodes, setCreatedCodes] = useState<string[] | null>(null);
    const [form] = Form.useForm<RedeemFormValues>();
    const onePerUser = Form.useWatch("onePerUser", form);
    const creditsInput = Form.useWatch("creditsInput", form);
    const count = Form.useWatch("count", form);
    const allowedCapability = Form.useWatch("allowedCapability", form);
    const expiresAt = Form.useWatch("expiresAt", form);
    const parsedCredits = parseRedeemCreditsInput(creditsInput);
    const amountMicrocredits = parsedCredits.ok ? parsedCredits.amountMicrocredits : null;

    const query = useQuery({
        queryKey: ["admin", "redeem-batches", token],
        queryFn: ({ signal }) => fetchAdminRedeemBatches(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取兑换码批次失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const items = query.data?.items || [];
    const loading = query.isFetching;

    const refreshBatches = () => queryClient.invalidateQueries({ queryKey: ["admin", "redeem-batches"] });

    const createMutation = useMutation({
        mutationFn: (payload: Parameters<typeof createAdminRedeemBatch>[0]) => createAdminRedeemBatch(payload),
        onSuccess: (result) => {
            setCreating(false);
            setCreatedCodes(result.codes || []);
            message.success("批次已创建，请立即保存兑换码");
            void refreshBatches();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "创建兑换码失败"),
    });

    const disableMutation = useMutation({
        mutationFn: (id: string) => disableAdminRedeemBatch(id),
        onSuccess: () => {
            message.success("已作废");
            void refreshBatches();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "作废失败"),
    });

    useEffect(() => {
        if (creating) {
            form.setFieldsValue({ creditsInput: "10", count: 10, onePerUser: true, allowedCapability: "all", note: "", expiresAt: null });
        }
    }, [creating, form]);

    const save = async () => {
        if (!token) return;
        let values: RedeemFormValues;
        try {
            values = await form.validateFields();
        } catch {
            return;
        }
        const parsed = parseRedeemCreditsInput(values.creditsInput);
        if (!parsed.ok) {
            message.error(parsed.error);
            return;
        }
        createMutation.mutate({
            amountMicrocredits: parsed.amountMicrocredits,
            count: values.count,
            note: values.note || "",
            onePerUser: values.onePerUser === true,
            allowedCapability: values.allowedCapability === "image" || values.allowedCapability === "video" ? values.allowedCapability : "",
            expiresAt: values.expiresAt ? values.expiresAt.toISOString() : "",
        });
    };

    const disableBatch = (row: AdminRedeemBatch) => {
        if (!token) return;
        modal.confirm({
            title: "作废批次",
            content: "作废后该批次未使用的兑换码将立即失效，确定继续？",
            okText: "作废",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: () => disableMutation.mutateAsync(row.id).catch((error) => { throw error; }),
        });
    };

    const copyCodes = async () => {
        if (!createdCodes?.length) return;
        try {
            await navigator.clipboard.writeText(createdCodes.join("\n"));
            message.success("已复制全部兑换码");
        } catch {
            message.error("复制失败，请手动选择文本");
        }
    };

    const columns: ProColumns<AdminRedeemBatch>[] = [
        { title: "备注", dataIndex: "note", ellipsis: true, render: (_, r) => r.note || "-" },
        { title: "额度", dataIndex: "amountMicrocredits", width: 120, render: (_, r) => formatRedeemCredits(r.amountMicrocredits) },
        { title: "数量", dataIndex: "count", width: 70 },
        { title: "可用", dataIndex: "availableCount", width: 70 },
        { title: "已兑", dataIndex: "redeemedCount", width: 70 },
        { title: "作废", dataIndex: "disabledCount", width: 70 },
        { title: "每人一次", dataIndex: "onePerUser", width: 90, render: (_, r) => (r.onePerUser ? <Tag color="blue">是</Tag> : <Tag>否</Tag>) },
        { title: "能力池", dataIndex: "allowedCapability", width: 90, render: (_, r) => formatAdminCapabilityLabel(r.allowedCapability, "不限") },
        { title: "过期", dataIndex: "expiresAt", width: 170, render: (_, r) => (r.expiresAt ? dayjs(r.expiresAt).format("YYYY-MM-DD HH:mm") : "不过期") },
        { title: "创建时间", dataIndex: "createdAt", width: 170, render: (_, r) => (r.createdAt ? dayjs(r.createdAt).format("YYYY-MM-DD HH:mm") : "-") },
        {
            title: "操作",
            width: 90,
            render: (_, row) => (
                <Button type="link" size="small" danger disabled={(row.availableCount || 0) <= 0} onClick={() => disableBatch(row)}>
                    作废
                </Button>
            ),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <ProTable<AdminRedeemBatch>
                rowKey="id"
                loading={loading}
                dataSource={items}
                columns={columns}
                search={false}
                cardProps={{ variant: "borderless" }}
                headerTitle={
                    <Space>
                        <Typography.Text strong>兑换码批次</Typography.Text>
                        <Tag>{items.length} 条</Tag>
                    </Space>
                }
                options={false}
                pagination={false}
                toolBarRender={() => [
                    <Tooltip key="refresh" title="刷新">
                        <Button icon={<RefreshCw size={14} />} loading={loading} onClick={() => void query.refetch()} aria-label="刷新" />
                    </Tooltip>,
                    <Button key="add" type="primary" icon={<Plus size={14} />} onClick={() => setCreating(true)}>
                        新建批次
                    </Button>,
                ]}
            />
            <Drawer
                title="新建兑换码批次"
                open={creating}
                onClose={() => setCreating(false)}
                width={520}
                destroyOnHidden
                footer={
                    <div className="flex justify-end gap-2">
                        <Button onClick={() => setCreating(false)}>取消</Button>
                        <Button type="primary" loading={createMutation.isPending} onClick={() => void save()}>
                            创建
                        </Button>
                    </div>
                }
            >
                <Form form={form} layout="vertical">
                    <Space.Compact block>
                        <Form.Item
                            name="creditsInput"
                            label="每码额度（算力点）"
                            style={{ width: "50%" }}
                            extra={
                                amountMicrocredits == null
                                    ? "按 1 算力 = 1,000,000 微积分换算为整数微积分提交"
                                    : `= ${amountMicrocredits.toLocaleString("zh-CN")} 微积分（整数提交）`
                            }
                            rules={[
                                {
                                    validator: async (_, value: unknown) => {
                                        const parsed = parseRedeemCreditsInput(typeof value === "string" ? value : value == null ? "" : String(value));
                                        if (!parsed.ok) throw new Error(parsed.error);
                                    },
                                },
                            ]}
                        >
                            <Input inputMode="decimal" allowClear autoComplete="off" placeholder="例如 10 或 1.5（最多 6 位小数）" style={{ width: "100%" }} />
                        </Form.Item>
                        <Form.Item
                            name="count"
                            label={
                                <span className="inline-flex items-center gap-1">
                                    生成数量
                                    <Tooltip title="最多 5000">
                                        <CircleHelp size={14} className="text-zinc-400" />
                                    </Tooltip>
                                </span>
                            }
                            rules={[{ required: true, message: "请填写数量" }]}
                            style={{ width: "50%" }}
                        >
                            <InputNumber min={1} max={5000} precision={0} style={{ width: "100%" }} />
                        </Form.Item>
                    </Space.Compact>
                    <Form.Item name="allowedCapability" label="限定能力池">
                        <Select options={capabilityOptions} />
                    </Form.Item>
                    <Form.Item name="expiresAt" label="过期时间">
                        <DatePicker showTime style={{ width: "100%" }} placeholder="不填则不过期" />
                    </Form.Item>
                    <Form.Item name="onePerUser" valuePropName="checked" className="mb-4">
                        <OnePerUserSwitch
                            checked={onePerUser === true}
                            description={
                                onePerUser
                                    ? "已开启：同一账号在本批次只能兑换一次"
                                    : "未限制：同一账号可兑换本批次多个兑换码"
                            }
                        />
                    </Form.Item>
                    <Form.Item name="note" label="备注">
                        <Input.TextArea rows={4} placeholder="可选，方便后续识别该批次" />
                    </Form.Item>
                </Form>
                <BatchPreview
                    amountMicrocredits={amountMicrocredits}
                    count={Number(count) || 0}
                    allowedCapability={allowedCapability || "all"}
                    onePerUser={onePerUser === true}
                    expiresAt={expiresAt || null}
                />
            </Drawer>
            <Modal
                title="兑换码（仅显示一次）"
                open={!!createdCodes}
                onCancel={() => setCreatedCodes(null)}
                footer={
                    <Space>
                        <Button onClick={() => void copyCodes()}>复制全部</Button>
                        <Button type="primary" onClick={() => setCreatedCodes(null)}>
                            已保存
                        </Button>
                    </Space>
                }
                width={560}
            >
                <Typography.Paragraph type="warning">请立即复制保存，关闭后无法再次查看明文。</Typography.Paragraph>
                <Input.TextArea value={(createdCodes || []).join("\n")} rows={12} readOnly />
            </Modal>
        </main>
    );
}
