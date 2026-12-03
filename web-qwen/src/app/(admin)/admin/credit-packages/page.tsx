"use client";

import { PlusOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Button, Form, Input, InputNumber, Modal, Space, Switch, Tag } from "antd";
import { useEffect, useState } from "react";

import { fetchAdminCreditPackages, saveAdminCreditPackage, type AdminCreditPackage } from "@/services/api/admin";
import { formatYuan } from "@/services/api/recharge";
import { useUserStore } from "@/stores/use-user-store";

export default function AdminCreditPackagesPage() {
    const token = useUserStore((state) => state.token);
    const [items, setItems] = useState<AdminCreditPackage[]>([]);
    const [loading, setLoading] = useState(false);
    const [editing, setEditing] = useState<Partial<AdminCreditPackage> | null>(null);
    const [form] = Form.useForm<AdminCreditPackage>();

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            const res = await fetchAdminCreditPackages(token, { pageSize: 200 });
            setItems(res.items);
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token]);

    useEffect(() => {
        if (editing) form.setFieldsValue({ enabled: true, validDays: 0, sortOrder: 0, ...editing });
    }, [editing, form]);

    const save = async () => {
        if (!token) return;
        const values = await form.validateFields();
        await saveAdminCreditPackage(token, { ...editing, ...values });
        setEditing(null);
        await load();
    };

    const columns: ProColumns<AdminCreditPackage>[] = [
        { title: "名称", dataIndex: "name", width: 160 },
        { title: "基础算力", dataIndex: "credits", width: 100 },
        { title: "赠送", dataIndex: "bonusCredits", width: 80 },
        { title: "有效天数", dataIndex: "validDays", width: 100, render: (_, r) => (r.validDays > 0 ? `${r.validDays} 天` : "永久") },
        { title: "实付", dataIndex: "payPriceCents", width: 100, render: (_, r) => formatYuan(r.payPriceCents) },
        { title: "原价", dataIndex: "originalPriceCents", width: 100, render: (_, r) => formatYuan(r.originalPriceCents) },
        { title: "排序", dataIndex: "sortOrder", width: 70 },
        { title: "状态", dataIndex: "enabled", width: 90, render: (_, r) => (r.enabled ? <Tag color="success">上架</Tag> : <Tag>下架</Tag>) },
        {
            title: "操作",
            width: 100,
            render: (_, row) => (
                <Button type="link" size="small" onClick={() => setEditing(row)}>
                    编辑
                </Button>
            ),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <ProTable<AdminCreditPackage>
                rowKey="id"
                loading={loading}
                dataSource={items}
                columns={columns}
                search={false}
                pagination={false}
                toolBarRender={() => [
                    <Button key="add" type="primary" icon={<PlusOutlined />} onClick={() => setEditing({})}>
                        新建套餐
                    </Button>,
                ]}
            />
            <Modal title={editing?.id ? "编辑套餐" : "新建套餐"} open={!!editing} onCancel={() => setEditing(null)} onOk={() => void save()} width={560}>
                <Form form={form} layout="vertical">
                    <Form.Item name="name" label="套餐名称" rules={[{ required: true }]}>
                        <Input />
                    </Form.Item>
                    <Space.Compact block>
                        <Form.Item name="credits" label="基础算力" rules={[{ required: true }]} style={{ width: "50%" }}>
                            <InputNumber min={0} precision={2} style={{ width: "100%" }} />
                        </Form.Item>
                        <Form.Item name="bonusCredits" label="赠送算力" style={{ width: "50%" }}>
                            <InputNumber min={0} precision={2} style={{ width: "100%" }} />
                        </Form.Item>
                    </Space.Compact>
                    <Form.Item name="validDays" label="有效天数" extra="0 表示永久有效">
                        <InputNumber min={0} style={{ width: "100%" }} />
                    </Form.Item>
                    <Space.Compact block>
                        <Form.Item name="payPriceCents" label="实付（分）" rules={[{ required: true }]} style={{ width: "50%" }}>
                            <InputNumber min={0} style={{ width: "100%" }} />
                        </Form.Item>
                        <Form.Item name="originalPriceCents" label="原价（分）" style={{ width: "50%" }}>
                            <InputNumber min={0} style={{ width: "100%" }} />
                        </Form.Item>
                    </Space.Compact>
                    <Form.Item name="badgeText" label="角标">
                        <Input placeholder="热销" />
                    </Form.Item>
                    <Form.Item name="marketingText" label="营销文案">
                        <Input.TextArea rows={3} />
                    </Form.Item>
                    <Form.Item name="sortOrder" label="排序">
                        <InputNumber style={{ width: "100%" }} />
                    </Form.Item>
                    <Form.Item name="enabled" label="上架" valuePropName="checked">
                        <Switch />
                    </Form.Item>
                </Form>
            </Modal>
        </main>
    );
}