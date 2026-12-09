"use client";

import { PlusOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, DatePicker, Form, Input, InputNumber, Modal, Select, Space, Switch, Tag, Typography } from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useState } from "react";

import { createAdminRedeemBatch, disableAdminRedeemBatch, fetchAdminRedeemBatches, type AdminRedeemBatch } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const CREDIT_SCALE = 1_000_000;

const capabilityOptions = [
    { label: "不限", value: "all" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
];

const capabilityLabel: Record<string, string> = {
    "": "不限",
    image: "图片",
    video: "视频",
};

type RedeemFormValues = {
    amountCredits: number;
    count: number;
    note?: string;
    onePerUser?: boolean;
    allowedCapability?: "all" | "image" | "video";
    expiresAt?: Dayjs | null;
};

function formatCredits(micro: number) {
    return Number.isFinite(micro) ? micro / CREDIT_SCALE : 0;
}

export default function AdminRedeemCodesPage() {
    const token = useUserStore((state) => state.token);
    const { message, modal } = App.useApp();
    const [items, setItems] = useState<AdminRedeemBatch[]>([]);
    const [loading, setLoading] = useState(false);
    const [creating, setCreating] = useState(false);
    const [createdCodes, setCreatedCodes] = useState<string[] | null>(null);
    const [form] = Form.useForm<RedeemFormValues>();

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            const res = await fetchAdminRedeemBatches(token);
            setItems(res.items || []);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取兑换码批次失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token]);

    useEffect(() => {
        if (creating) {
            form.setFieldsValue({ amountCredits: 10, count: 10, onePerUser: true, allowedCapability: "all", note: "", expiresAt: null });
        }
    }, [creating, form]);

    const save = async () => {
        if (!token) return;
        const values = await form.validateFields();
        try {
            const result = await createAdminRedeemBatch(token, {
                amountCredits: values.amountCredits,
                count: values.count,
                note: values.note || "",
                onePerUser: values.onePerUser === true,
                allowedCapability: values.allowedCapability === "image" || values.allowedCapability === "video" ? values.allowedCapability : "",
                expiresAt: values.expiresAt ? values.expiresAt.toISOString() : "",
            });
            setCreating(false);
            setCreatedCodes(result.codes || []);
            message.success("批次已创建，请立即保存兑换码");
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "创建兑换码失败");
        }
    };

    const disableBatch = (row: AdminRedeemBatch) => {
        if (!token) return;
        modal.confirm({
            title: "作废批次",
            content: "作废后该批次未使用的兑换码将立即失效，确定继续？",
            okText: "作废",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                try {
                    await disableAdminRedeemBatch(token, row.id);
                    message.success("已作废");
                    await load();
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "作废失败");
                    throw error;
                }
            },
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
        { title: "额度", dataIndex: "amountMicrocredits", width: 100, render: (_, r) => formatCredits(r.amountMicrocredits) },
        { title: "数量", dataIndex: "count", width: 70 },
        { title: "可用", dataIndex: "availableCount", width: 70 },
        { title: "已兑", dataIndex: "redeemedCount", width: 70 },
        { title: "作废", dataIndex: "disabledCount", width: 70 },
        { title: "每人一次", dataIndex: "onePerUser", width: 90, render: (_, r) => (r.onePerUser ? <Tag color="blue">是</Tag> : <Tag>否</Tag>) },
        { title: "能力池", dataIndex: "allowedCapability", width: 90, render: (_, r) => capabilityLabel[r.allowedCapability] || "不限" },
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
                pagination={false}
                toolBarRender={() => [
                    <Button key="add" type="primary" icon={<PlusOutlined />} onClick={() => setCreating(true)}>
                        新建批次
                    </Button>,
                ]}
            />
            <Modal title="新建兑换码批次" open={creating} onCancel={() => setCreating(false)} onOk={() => void save()} width={520} destroyOnHidden>
                <Form form={form} layout="vertical">
                    <Space.Compact block>
                        <Form.Item name="amountCredits" label="每码额度（算力点）" rules={[{ required: true, message: "请填写额度" }]} style={{ width: "50%" }}>
                            <InputNumber min={0.01} precision={2} style={{ width: "100%" }} />
                        </Form.Item>
                        <Form.Item name="count" label="生成数量" rules={[{ required: true, message: "请填写数量" }]} extra="最多 5000" style={{ width: "50%" }}>
                            <InputNumber min={1} max={5000} precision={0} style={{ width: "100%" }} />
                        </Form.Item>
                    </Space.Compact>
                    <Form.Item name="note" label="备注">
                        <Input />
                    </Form.Item>
                    <Form.Item name="allowedCapability" label="限定能力池">
                        <Select options={capabilityOptions} />
                    </Form.Item>
                    <Form.Item name="expiresAt" label="过期时间">
                        <DatePicker showTime style={{ width: "100%" }} placeholder="不填则不过期" />
                    </Form.Item>
                    <Form.Item name="onePerUser" label="每用户限兑一次" valuePropName="checked">
                        <Switch />
                    </Form.Item>
                </Form>
            </Modal>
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
