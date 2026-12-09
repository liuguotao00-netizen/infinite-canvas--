"use client";

import { QuestionCircleOutlined } from "@ant-design/icons";
import { Card, Col, Flex, Form, Input, InputNumber, Row, Switch, Tooltip, Typography, type FormInstance } from "antd";
import { useEffect, useMemo } from "react";

import { emptyS3StorageProvider } from "@/components/admin-settings/settings-constants";
import { normalizeStorageProvider } from "@/components/admin-settings/settings-normalize";
import { storageConnectionFieldsDirty } from "@/lib/storage-connection";
import { storageVendorLabel, type StorageVendor } from "@/lib/storage-vendor";
import type { AdminSettings, AdminStorageProvider } from "@/services/api/admin";

import { StorageProviderCard } from "./storage-provider-card";
import type { useStorageSettings } from "./use-storage-settings";

const CLOUD_PROVIDER_INDEX = 0;

function FieldLabel({ title, tip }: { title: string; tip?: string }) {
    if (!tip) return title;
    return (
        <Flex align="center" gap={6}>
            <span>{title}</span>
            <Tooltip title={tip}>
                <QuestionCircleOutlined className="cursor-help text-sm font-normal text-stone-400" aria-label={`${title}说明`} />
            </Tooltip>
        </Flex>
    );
}

type StorageSettingsSectionProps = {
    form: FormInstance<AdminSettings>;
    storage: ReturnType<typeof useStorageSettings>;
    activeVendor: StorageVendor;
    storageProviders: AdminStorageProvider[];
};

export function StorageSettingsSection({ form, storage, activeVendor, storageProviders }: StorageSettingsSectionProps) {
    const watchedProviders = (Form.useWatch(["private", "storage", "providers"], form) || []) as AdminStorageProvider[];
    const providers = storageProviders.length > 0 ? storageProviders : watchedProviders;
    const showCloudProvider = activeVendor !== "local" && providers.length > 0;

    const providerField = useMemo(
        () => ({
            name: CLOUD_PROVIDER_INDEX,
            key: `storage-provider-${activeVendor}`,
            isListField: true as const,
        }),
        [activeVendor],
    );

    const { connectionTest, invalidateConnectionTest } = storage;

    useEffect(() => {
        if (!showCloudProvider || !connectionTest) return;
        const provider = normalizeStorageProvider(providers[CLOUD_PROVIDER_INDEX]);
        if (storageConnectionFieldsDirty(connectionTest.fingerprint, provider)) {
            invalidateConnectionTest();
        }
    }, [providers, showCloudProvider, connectionTest, invalidateConnectionTest]);

    const connectionOk = connectionTest?.ok === true;
    const connectionMessage = connectionTest?.message;
    const provider = providers[CLOUD_PROVIDER_INDEX] || emptyS3StorageProvider;

    return (
        <Flex vertical gap={16}>
            <Card size="small" title={activeVendor === "local" ? "2. 平台存储策略" : `2. 配置 ${storageVendorLabel(activeVendor)} 接入`}>
                <Row gutter={16}>
                    <Col xs={24} md={8}>
                        <Form.Item label="当前模式">
                            <Input disabled value={activeVendor === "local" ? "服务器本地 / 未启用对象存储" : `对象存储 · ${storageVendorLabel(activeVendor)}`} />
                        </Form.Item>
                    </Col>
                    {activeVendor === "local" ? (
                        <Col xs={24} md={16}>
                            <Form.Item
                                name={["private", "storage", "serverPublicBaseUrl"]}
                                label={<FieldLabel title="站点根地址" tip="用于生成本地资源访问链接，填写站点根地址，不要带 /api。新增文件写入服务器 data/resources 目录。" />}
                                rules={[{ required: true, message: "请填写站点根地址" }]}
                            >
                                <Input placeholder="https://canvas.example.com" />
                            </Form.Item>
                        </Col>
                    ) : null}
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "autoSyncAllAssets"]} label={<FieldLabel title="全部素材云端同步" tip="开启后上传与生成结果优先写入系统云存储。" />} valuePropName="checked">
                            <Switch disabled={activeVendor === "local"} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "capacityCheck", "enabled"]} label="定时统计容量" valuePropName="checked">
                            <Switch disabled={activeVendor === "local"} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "capacityCheck", "cron"]} label="容量统计 Cron">
                            <Input placeholder="0 */6 * * *" disabled={activeVendor === "local"} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "capacityLimitBytes"]} label={<FieldLabel title="容量上限(字节)" tip="默认 9GB，达到上限后会自动禁用该配置。" />}>
                            <InputNumber min={1} className="!w-full" disabled={activeVendor === "local"} />
                        </Form.Item>
                    </Col>
                    <Col xs={24}>
                        <Typography.Paragraph type="secondary" className="!mb-0 text-sm">
                            账号文件、画布与任务等配额请在「运行时配额」页配置。
                        </Typography.Paragraph>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "localOffloadBudgetBytes"]} label={<FieldLabel title="本地下沉预算(字节)" tip="0 表示使用系统默认。" />}>
                            <InputNumber min={0} className="!w-full" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "offloadEnabled"]} label={<FieldLabel title="启用下沉" tip="关闭后不再将本地资源下沉到对象存储。" />} valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                </Row>

                {activeVendor === "local" ? (
                    <Typography.Paragraph type="secondary" className="!mb-0 text-sm">
                        当前使用服务器本地磁盘。登录用户的新上传写入部署目录；填写站点根地址后由后端代理读取。已有云对象仍按索引读取。
                    </Typography.Paragraph>
                ) : null}

                {showCloudProvider ? (
                    <StorageProviderCard
                        key={providerField.key}
                        field={providerField}
                        provider={provider}
                        form={form}
                        measuring={storage.measuringProviderIndex === CLOUD_PROVIDER_INDEX}
                        onMeasure={() => void storage.measureProviderAt(CLOUD_PROVIDER_INDEX)}
                        testing={storage.testingProviderIndex === CLOUD_PROVIDER_INDEX}
                        onTest={() => void storage.testProviderAt(CLOUD_PROVIDER_INDEX)}
                        connectionOk={connectionOk}
                        connectionMessage={connectionMessage}
                        hideRemove
                    />
                ) : null}
            </Card>
        </Flex>
    );
}