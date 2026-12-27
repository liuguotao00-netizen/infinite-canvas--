import { CircleHelp, Crosshair } from "lucide-react";
import { Button, Card, Col, Flex, Form, Input, InputNumber, Row, Switch, Tooltip, Typography, type FormInstance } from "antd";
import { useEffect, useMemo } from "react";

import { emptyS3StorageProvider } from "@/features/admin/components/admin-settings/settings-constants";
import { normalizeStorageProvider } from "@/features/admin/components/admin-settings/settings-normalize";
import { storageConnectionFieldsDirty } from "@/features/admin/lib/storage-connection";
import { storageVendorLabel, type StorageVendor } from "@/features/admin/lib/storage-vendor";
import type { AdminPrivateStorageSettings, AdminStorageProvider } from "@/features/admin";

import { StorageProviderCard } from "./storage-provider-card";
import type { useStorageSettings } from "./use-storage-settings";

const CLOUD_PROVIDER_INDEX = 0;

function FieldLabel({ title, tip }: { title: string; tip?: string }) {
    if (!tip) return title;
    return (
        <Flex align="center" gap={6}>
            <span>{title}</span>
            <Tooltip title={tip}>
                <CircleHelp size={14} className="cursor-help font-normal text-zinc-400" aria-label={`${title}说明`} />
            </Tooltip>
        </Flex>
    );
}

type StorageSettingsSectionProps = {
    form: FormInstance<AdminPrivateStorageSettings>;
    storage: ReturnType<typeof useStorageSettings>;
    activeVendor: StorageVendor;
    storageProviders: AdminStorageProvider[];
    onFieldChange: () => void;
};

export function StorageSettingsSection({ form, storage, activeVendor, storageProviders, onFieldChange }: StorageSettingsSectionProps) {
    const watchedProviders = (Form.useWatch("providers", form) || []) as AdminStorageProvider[];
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
                                    <Form.Item name="serverPublicBaseUrl" noStyle rules={[{ required: true, message: "请填写服务器访问地址" }]}>
                                        <Input placeholder="https://canvas.example.com" aria-label="服务器访问地址" />
                                    </Form.Item>
                                    <Button
                                        icon={<Crosshair size={14} />}
                                        onClick={() => {
                                            form.setFieldValue("serverPublicBaseUrl", window.location.origin);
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
                        <Form.Item name="allowPrivateProxy" label={<FieldLabel title="内网源站代理" tip="对象存储源站不可公网直连时，仅模型输入参考素材允许经后端代理读取。" />} valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["capacityCheck", "enabled"]} label="定时统计容量" valuePropName="checked">
                            <Switch disabled={activeVendor === "local"} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["capacityCheck", "cron"]} label="容量统计 Cron">
                            <Input placeholder="0 */6 * * *" disabled={activeVendor === "local"} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name="capacityLimitBytes" label={<FieldLabel title="容量告警阈值(字节)" tip="0 表示不限；配置正数后，达到上限仅告警，不会自动禁用配置。" />}>
                            <InputNumber min={0} className="!w-full" disabled={activeVendor === "local"} />
                        </Form.Item>
                    </Col>
                    <Col xs={24}>
                        <Typography.Paragraph type="secondary" className="!mb-0 text-sm">
                            账号文件、画布与任务等配额请在「运行时配额」页配置。
                        </Typography.Paragraph>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name="localOffloadBudgetBytes" label={<FieldLabel title="本地下沉预算(字节)" tip="0 表示使用系统默认。" />}>
                            <InputNumber min={0} className="!w-full" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name="offloadEnabled" label={<FieldLabel title="启用下沉" tip="关闭后不再将本地资源下沉到对象存储。" />} valuePropName="checked">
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
                        connectionOk={connectionOk}
                        connectionMessage={connectionMessage}
                        onFieldChange={onFieldChange}
                        hideRemove
                    />
                ) : null}
            </Card>
        </Flex>
    );
}
