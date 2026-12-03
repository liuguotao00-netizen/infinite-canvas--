"use client";

import { DeleteOutlined, ExclamationCircleOutlined, PlusOutlined, SaveOutlined } from "@ant-design/icons";
import { App, Button, Card, Flex, Form, Input, Space, Switch, Table, Tooltip, type FormListFieldData } from "antd";
import { useEffect, useState } from "react";

import { saveAdminSiteSetting, type AdminSiteAnnouncement } from "@/services/api/admin";
import { useConfigStore } from "@/stores/use-config-store";

import { normalizeSite } from "./site-normalize";

type AnnouncementSectionProps = {
    token?: string;
    value: AdminSiteAnnouncement[];
    onSaved: (announcements: AdminSiteAnnouncement[]) => void;
};

export function AnnouncementSection({ token, value, onSaved }: AnnouncementSectionProps) {
    const { message } = App.useApp();
    const [form] = Form.useForm<{ announcements: AdminSiteAnnouncement[] }>();
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        form.setFieldsValue({ announcements: value });
    }, [form, value]);

    const saveSection = async () => {
        if (!token) return;
        try {
            await form.validateFields();
        } catch {
            return;
        }
        setSaving(true);
        try {
            const announcements = form.getFieldValue("announcements") as AdminSiteAnnouncement[];
            const saved = normalizeSite(await saveAdminSiteSetting(token, { announcements }));
            form.setFieldsValue({ announcements: saved.announcements });
            onSaved(saved.announcements);
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success("站点公告已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <Form form={form} layout="vertical" initialValues={{ announcements: [] }} requiredMark={false}>
            <Form.List name="announcements">
                {(fields, { add, remove }) => (
                    <Card
                        size="small"
                        styles={{ header: { minHeight: 56, paddingBlock: 12 } }}
                        title={
                            <Flex align="center" gap={6}>
                                <span>站点公告</span>
                                <Tooltip title="内容支持 [文字](链接) 写法，可轮播展示；关闭的条目不会展示">
                                    <ExclamationCircleOutlined className="cursor-help text-stone-400" />
                                </Tooltip>
                            </Flex>
                        }
                        extra={
                            <Space>
                                <Button icon={<PlusOutlined />} onClick={() => add({ content: "", enabled: true })}>
                                    新增公告
                                </Button>
                                <Button type="primary" icon={<SaveOutlined />} loading={saving} onClick={() => void saveSection()}>
                                    保存站点公告
                                </Button>
                            </Space>
                        }
                    >
                        <Table<FormListFieldData>
                            rowKey="key"
                            size="small"
                            pagination={false}
                            dataSource={fields}
                            locale={{ emptyText: "暂无公告，点击右上角按钮新增" }}
                            scroll={{ x: 640 }}
                            columns={[
                                {
                                    title: "公告内容",
                                    render: (_, field) => (
                                        <Form.Item name={[field.name, "content"]} style={{ marginBottom: 0 }} rules={[{ required: true, whitespace: true, message: "请输入公告内容" }]}>
                                            <Input.TextArea autoSize={{ minRows: 1, maxRows: 3 }} placeholder="例如：微信交流群现已开放 [扫码加入](https://example.com)" />
                                        </Form.Item>
                                    ),
                                },
                                {
                                    title: "启用",
                                    width: 90,
                                    render: (_, field) => (
                                        <Form.Item name={[field.name, "enabled"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                            <Switch />
                                        </Form.Item>
                                    ),
                                },
                                {
                                    title: "操作",
                                    width: 80,
                                    render: (_, field) => <Button danger type="text" icon={<DeleteOutlined />} aria-label={`删除第 ${field.name + 1} 条公告`} onClick={() => remove(field.name)} />,
                                },
                            ]}
                        />
                    </Card>
                )}
            </Form.List>
        </Form>
    );
}
