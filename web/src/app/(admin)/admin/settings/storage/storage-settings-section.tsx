"use client";

import { PlusOutlined } from "@ant-design/icons";
import { Button, Card, Col, Flex, Form, Input, InputNumber, Row, Switch, type FormInstance } from "antd";

import { emptyS3StorageProvider } from "@/components/admin-settings/settings-constants";
import { newAdminStorageProvider } from "@/components/admin-settings/settings-normalize";
import type { AdminSettings, AdminStorageProvider } from "@/services/api/admin";

import { StorageProviderCard } from "./storage-provider-card";
import { useStorageSettings } from "./use-storage-settings";

type StorageSettingsSectionProps = {
    form: FormInstance<AdminSettings>;
    onSettingsChange: (settings: AdminSettings) => void;
};

export function StorageSettingsSection({ form, onSettingsChange }: StorageSettingsSectionProps) {
    const storageProviders = (Form.useWatch(["private", "storage", "providers"], form) || []) as AdminStorageProvider[];
    const { measuringProviderIndex, measureProviderAt } = useStorageSettings({ form, onSettingsChange });

    return (
        <Flex vertical gap={12}>
            <Card size="small" title="数据存储">
                <Row gutter={16}>
                    <Col xs={24} md={6}>
                        <Form.Item label="存储模式" extra="根据对象存储配置和启用状态自动识别。">
                            <Input disabled value="自动识别 (动态切换)" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["private", "storage", "allowUserProvider"]} label="允许用户配置 S3/WebDAV" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["private", "storage", "allowUserGlobalProvider"]} label="允许用户使用全局配置渠道" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["private", "storage", "autoSyncAllAssets"]} label="全部素材云端同步" extra="上传、导入及生成的图片、视频、音频自动同步到可用云存储；关闭保持原有行为" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "capacityCheck", "enabled"]} label="定时统计容量" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "capacityCheck", "cron"]} label="容量统计 Cron">
                            <Input placeholder="0 */6 * * *" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "storage", "capacityLimitBytes"]} label="容量上限(字节)" extra="默认 9GB，达到上限后会自动禁用该配置。">
                            <InputNumber min={1} className="!w-full" />
                        </Form.Item>
                    </Col>
                </Row>
                <Form.List name={["private", "storage", "providers"]}>
                    {(fields, { add, remove }) => (
                        <Flex vertical gap={12}>
                            <Button icon={<PlusOutlined />} onClick={() => add(newAdminStorageProvider("s3", storageProviders))}>
                                新增 S3/R2 配置
                            </Button>
                            <Button icon={<PlusOutlined />} onClick={() => add(newAdminStorageProvider("webdav", storageProviders))}>
                                新增 WebDAV 配置
                            </Button>
                            {fields.map((field) => {
                                const provider = storageProviders[field.name] || emptyS3StorageProvider;
                                return (
                                    <StorageProviderCard
                                        key={field.key}
                                        field={field}
                                        provider={provider}
                                        form={form}
                                        measuring={measuringProviderIndex === field.name}
                                        onMeasure={() => void measureProviderAt(field.name)}
                                        onRemove={() => remove(field.name)}
                                    />
                                );
                            })}
                        </Flex>
                    )}
                </Form.List>
            </Card>
        </Flex>
    );
}
