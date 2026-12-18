"use client";

import { AimOutlined, QuestionCircleOutlined } from "@ant-design/icons";
import { Button, Card, Col, Flex, Form, Input, InputNumber, Row, Switch, Tooltip, Typography, type FormInstance } from "antd";
import { useEffect, useMemo } from "react";

import { emptyS3StorageProvider } from "@/components/admin-settings/settings-constants";
import { normalizeStorageProvider } from "@/components/admin-settings/settings-normalize";
import { storageConnectionFieldsDirty, storageConnectionFingerprint } from "@/lib/storage-connection";
import { storageVendorLabel, type StorageVendor } from "@/lib/storage-vendor";
import type { AdminSettings, AdminStorageProvider } from "@/services/api/admin";

import { StorageProviderCard } from "./storage-provider-card";
import type { useStorageSettings } from "./use-storage-settings";

const CLOUD_PROVIDER_INDEX = 0;
const SERVER_ADDRESS_PATH: (string | number)[] = ["private", "storage", "serverPublicBaseUrl"];

function FieldLabel({ title, tip }: { title: string; tip?: string }) {
    if (!tip) return title;
    return (
        <Flex align="center" gap={6}>
            <span>{title}</span>
            <Tooltip title={tip}>
                <QuestionCircleOutlined className="cursor-help text-sm font-normal text-zinc-400" aria-label={`${title}说明`} />
            </Tooltip>
        </Flex>
    );
}

type StorageSettingsSectionProps = {
    form: FormInstance<AdminSettings>;
    storage: ReturnType<typeof useStorageSettings>;
    activeVendor: StorageVendor;
    storageProviders: AdminStorageProvider[];
    savedStorage?: AdminSettings["private"]["storage"];
    onFieldChange: () => void;
};

export function StorageSettingsSection({ form, storage, activeVendor, storageProviders, savedStorage, onFieldChange }: StorageSettingsSectionProps) {
    const watchedProviders = (Form.useWatch(["private", "storage", "providers"], form) || []) as AdminStorageProvider[];
    const providers = watchedProviders.length > 0 ? watchedProviders : storageProviders;
    const showCloudProvider = activeVendor !== "local" && providers.length > 0;

    const providerField = useMemo(
        () => ({
            name: CLOUD_PROVIDER_INDEX,
            key: CLOUD_PROVIDER_INDEX,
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
    const savedProvider = (savedStorage?.providers || [])[0];
    const currentFingerprint = storageConnectionFingerprint(normalizeStorageProvider(provider));
    const savedFingerprint = savedProvider ? storageConnectionFingerprint(normalizeStorageProvider(savedProvider)) : "";
    const savedTestOk = !connectionTest && Boolean(provider.testedAt) && currentFingerprint === savedFingerprint;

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
                                label={<FieldLabel title="服务器访问地址" tip="本地资源的短时签名链接由它拼出，上游模型需要能访问该地址；填写站点根地址，不要包含 /api、查询参数或片段。" />}
                                required
                            >
                                <Flex gap={8}>
                                    <Form.Item name={SERVER_ADDRESS_PATH} noStyle rules={[{ required: true, message: "请填写服务器访问地址" }]}>
                                        <Input placeholder="https://canvas.example.com" aria-label="服务器访问地址" />
                                    </Form.Item>
                                    <Button
                                        icon={<AimOutlined />}
                                        onClick={() => {
                                            form.setFieldsValue({ private: { ...form.getFieldValue("private"), storage: { ...form.getFieldValue(["private", "storage"]), serverPublicBaseUrl: window.location.origin } } });
                                            onFieldChange();
                                            invalidateConnectionTest();
                                        }}
                                    >
                                        使用当前地址
                                    </Button>
                                </Flex>
                            </Form.Item>
                        </Col>
                    ) : null}
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "allowPrivateProxy"]} label={<FieldLabel title="内网源站代理" tip="对象存储源站不可公网直连时，仅模型输入参考素材允许经后端代理读取。" />} valuePropName="checked">
                            <Switch />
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
                        当前使用服务器本地 Resource：无对象存储也可生成与上传，取回走 /api/resources/{"{id}"}/file。已有云对象按存储位置快照读取。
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
                        connectionOk={connectionOk || savedTestOk}
                        connectionMessage={connectionMessage}
                        savedTestOk={savedTestOk}
                        onFieldChange={onFieldChange}
                        hideRemove
                    />
                ) : null}
            </Card>
        </Flex>
    );
}
