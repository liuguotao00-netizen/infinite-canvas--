"use client";

import { QuestionCircleOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import { App, Button, Card, Col, Flex, Form, InputNumber, Row, Space, Tooltip, Typography } from "antd";
import { useEffect, useState } from "react";

import { emptySettings } from "@/components/admin-settings/settings-constants";
import {
    fetchAdminRuntimePolicy,
    resetAdminRuntimePolicy,
    saveAdminRuntimePolicy,
    type AdminRuntimePolicy,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

type Field = { name: (string | number)[]; label: string; extra: string; unit: string; min?: number; max: number };

const resourceFields: Field[] = [
    { name: ["resource", "resourceUploadMB"], label: "普通资源单文件", extra: "素材上传和远程导入的单文件上限。", unit: "MB", max: 999 },
    { name: ["resource", "generatedFileMB"], label: "单个生成资源", extra: "上游生成响应和落库资源的单文件上限。", unit: "MB", max: 999 },
    { name: ["resource", "dailyUploadMB"], label: "每日上传总量", extra: "按 UTC 自然日累计资源与附件上传。", unit: "MB", max: 999_999 },
    { name: ["resource", "storedFileGB"], label: "账号文件总量", extra: "资源文件合计；扩容 grant 另加。总量硬帽 1PiB。", unit: "GB", max: 999 },
    { name: ["resource", "structuredDataMB"], label: "结构化数据总量", extra: "仅计入画布和素材。", unit: "MB", max: 999_999 },
    { name: ["resource", "taskDataGB"], label: "任务数据总量", extra: "任务历史与结果合计。", unit: "GB", max: 999 },
    { name: ["resource", "assetCount"], label: "素材数量", extra: "单账号可保存的素材记录数。", unit: "条", max: 999_999_999 },
    { name: ["resource", "canvasCount"], label: "画布数量", extra: "单账号可保存的画布数量。", unit: "个", max: 999_999_999 },
    { name: ["resource", "taskCount"], label: "任务历史数量", extra: "单账号保留的任务历史记录数。", unit: "条", max: 999_999_999 },
    { name: ["resource", "apiCallLogCount"], label: "请求日志数量", extra: "单账号保留的上游请求日志数。", unit: "条", max: 999_999_999 },
    { name: ["resource", "recycleBinRetentionDays"], label: "回收站自动清理时间", extra: "0 表示不自动清理。", unit: "天", min: 0, max: 365 },
    { name: ["resource", "agentHistoryMB"], label: "每账号 Agent 历史容量", extra: "会话与快照上限。", unit: "MiB", max: 999_999 },
];

const storageFields: Field[] = [
    { name: ["storage", "transferTimeoutSeconds"], label: "对象存储传输超时", extra: "上传、下载、删除与连接测试的最长等待。", unit: "秒", min: 10, max: 3600 },
    { name: ["storage", "accessURLTTLSeconds"], label: "访问地址有效期", extra: "浏览器访问对象资源的签名有效期。", unit: "秒", min: 60, max: 2_592_000 },
    { name: ["storage", "providerAccessURLTTLSeconds"], label: "厂商访问地址有效期", extra: "模型或其他外部厂商读取对象时的地址有效期。", unit: "秒", min: 300, max: 86_400 },
    { name: ["storage", "nonSeekableBufferMB"], label: "非可寻址上传缓冲", extra: "S3 接收不可重复读取请求体时的最大内存缓冲。", unit: "MB", max: 999 },
    { name: ["storage", "errorBodyKB"], label: "错误响应保留", extra: "对象存储错误响应中最多保留的诊断内容。", unit: "KB", max: 1024 },
];

function FieldLabel({ title, extra }: { title: string; extra: string }) {
    return (
        <Flex align="center" gap={6}>
            <span>{title}</span>
            <Tooltip title={extra}>
                <QuestionCircleOutlined className="cursor-help text-sm font-normal text-stone-400" aria-label={`${title}说明`} />
            </Tooltip>
        </Flex>
    );
}

export default function AdminRuntimePolicyPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [form] = Form.useForm<AdminRuntimePolicy>();
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            form.setFieldsValue(await fetchAdminRuntimePolicy(token));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取运行时配额失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token]);

    const save = async () => {
        if (!token) return;
        setSaving(true);
        try {
            const saved = await saveAdminRuntimePolicy(token, form.getFieldsValue(true));
            form.setFieldsValue(saved);
            message.success("运行时配额已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    const reset = async () => {
        if (!token) return;
        setSaving(true);
        try {
            form.setFieldsValue(await resetAdminRuntimePolicy(token));
            message.success("已恢复默认配额");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "重置失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap>
                        <div>
                            <Typography.Title level={5} className="!mb-0">
                                运行时配额
                            </Typography.Title>
                            <Typography.Paragraph type="secondary" className="!mb-0">
                                账号文件、画布素材、任务与对象存储传输边界。对象存储厂商配置在「存储服务」。
                            </Typography.Paragraph>
                        </div>
                        <Space wrap>
                            <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>
                                刷新
                            </Button>
                            <Button onClick={() => void reset()} loading={saving}>
                                恢复默认
                            </Button>
                            <Button type="primary" icon={<SaveOutlined />} loading={saving} onClick={() => void save()}>
                                保存
                            </Button>
                        </Space>
                    </Flex>
                </Card>
                <Form form={form} layout="vertical" initialValues={emptySettings.private.runtime} component="div">
                    <Card title="资源配额" loading={loading}>
                        <Row gutter={16}>
                            {resourceFields.map((field) => (
                                <Col xs={24} md={8} key={field.name.join(".")}>
                                    <Form.Item name={field.name} label={<FieldLabel title={field.label} extra={field.extra} />}>
                                        <InputNumber min={field.min ?? 1} max={field.max} addonAfter={field.unit} className="!w-full" />
                                    </Form.Item>
                                </Col>
                            ))}
                        </Row>
                    </Card>
                    <Card title="对象存储传输" className="mt-4" loading={loading}>
                        <Row gutter={16}>
                            {storageFields.map((field) => (
                                <Col xs={24} md={8} key={field.name.join(".")}>
                                    <Form.Item name={field.name} label={<FieldLabel title={field.label} extra={field.extra} />}>
                                        <InputNumber min={field.min ?? 1} max={field.max} addonAfter={field.unit} className="!w-full" />
                                    </Form.Item>
                                </Col>
                            ))}
                        </Row>
                    </Card>
                </Form>
            </Flex>
        </main>
    );
}