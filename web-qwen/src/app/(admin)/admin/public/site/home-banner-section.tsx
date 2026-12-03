"use client";

import { DeleteOutlined, ExclamationCircleOutlined, PlusOutlined, SaveOutlined } from "@ant-design/icons";
import { App, Button, Card, Flex, Form, Input, Space, Switch, Table, Tooltip, type FormListFieldData, type FormInstance } from "antd";
import { useEffect, useState } from "react";

import { saveAdminSiteSetting, type AdminSiteHomeBanner } from "@/services/api/admin";
import { useConfigStore } from "@/stores/use-config-store";

import { normalizeSite } from "./site-normalize";

type HomeBannerSectionProps = {
    token?: string;
    value: AdminSiteHomeBanner[];
    onSaved: (homeBanners: AdminSiteHomeBanner[]) => void;
};

export function HomeBannerSection({ token, value, onSaved }: HomeBannerSectionProps) {
    const { message } = App.useApp();
    const [form] = Form.useForm<{ homeBanners: AdminSiteHomeBanner[] }>();
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        form.setFieldsValue({ homeBanners: value });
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
            const homeBanners = form.getFieldValue("homeBanners") as AdminSiteHomeBanner[];
            const saved = normalizeSite(await saveAdminSiteSetting(token, { homeBanners }));
            form.setFieldsValue({ homeBanners: saved.homeBanners });
            onSaved(saved.homeBanners);
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success("首页走马灯已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <Form form={form} layout="vertical" initialValues={{ homeBanners: [] }} requiredMark={false}>
            <Form.List name="homeBanners">
                {(fields, { add, remove }) => (
                    <Card
                        size="small"
                        styles={{ header: { minHeight: 56, paddingBlock: 12 } }}
                        title={
                            <Flex align="center" gap={6}>
                                <span>首页走马灯</span>
                                <Tooltip title="图片可填写站内路径（如 /banners/xxx.webp）或完整图片地址；关闭的条目不会展示">
                                    <ExclamationCircleOutlined className="cursor-help text-stone-400" />
                                </Tooltip>
                            </Flex>
                        }
                        extra={
                            <Space>
                                <Button icon={<PlusOutlined />} onClick={() => add({ imageUrl: "", videoUrl: "", linkUrl: "", alt: "", enabled: true })}>
                                    新增 Banner
                                </Button>
                                <Button type="primary" icon={<SaveOutlined />} loading={saving} onClick={() => void saveSection()}>
                                    保存首页走马灯
                                </Button>
                            </Space>
                        }
                    >
                        <Table<FormListFieldData>
                            rowKey="key"
                            size="small"
                            pagination={false}
                            dataSource={fields}
                            locale={{ emptyText: "暂无图片，点击右上角按钮新增" }}
                            scroll={{ x: 1080 }}
                            columns={[
                                {
                                    title: "预览",
                                    width: 150,
                                    render: (_, field) => <BannerImagePreview form={form} name={field.name} />,
                                },
                                {
                                    title: "图片地址",
                                    width: 260,
                                    render: (_, field) => (
                                        <Form.Item name={[field.name, "imageUrl"]} style={{ marginBottom: 0 }} rules={[{ required: true, whitespace: true, message: "请填写图片地址" }]}>
                                            <Input placeholder="/banners/example.webp 或 https://..." />
                                        </Form.Item>
                                    ),
                                },
                                {
                                    title: "图片描述",
                                    width: 180,
                                    render: (_, field) => (
                                        <Form.Item name={[field.name, "alt"]} style={{ marginBottom: 0 }}>
                                            <Input placeholder="留空时使用序号" />
                                        </Form.Item>
                                    ),
                                },
                                {
                                    title: "视频地址",
                                    width: 200,
                                    render: (_, field) => (
                                        <Form.Item name={[field.name, "videoUrl"]} style={{ marginBottom: 0 }}>
                                            <Input placeholder="可选，点击后播放" />
                                        </Form.Item>
                                    ),
                                },
                                {
                                    title: "跳转链接",
                                    width: 200,
                                    render: (_, field) => (
                                        <Form.Item name={[field.name, "linkUrl"]} style={{ marginBottom: 0 }}>
                                            <Input placeholder="可选，新窗口打开" />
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
                                    render: (_, field) => <Button danger type="text" icon={<DeleteOutlined />} aria-label={`删除第 ${field.name + 1} 张图片`} onClick={() => remove(field.name)} />,
                                },
                            ]}
                        />
                    </Card>
                )}
            </Form.List>
        </Form>
    );
}

function BannerImagePreview({ form, name }: { form: FormInstance<{ homeBanners: AdminSiteHomeBanner[] }>; name: number }) {
    const imageUrl = Form.useWatch(["homeBanners", name, "imageUrl"], form) as string | undefined;
    if (!imageUrl) {
        return <div className="flex h-14 w-24 items-center justify-center rounded border border-dashed border-stone-300 text-xs text-stone-400 dark:border-stone-700">暂无预览</div>;
    }
    return <img src={imageUrl} alt="" className="h-14 w-24 rounded border border-stone-200 object-cover dark:border-stone-700" />;
}
