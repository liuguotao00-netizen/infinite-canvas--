"use client";

import { QuestionCircleOutlined, SaveOutlined } from "@ant-design/icons";

import { App, Button, Card, Flex, Form, Space, Tooltip, Typography } from "antd";

import { emptySettings } from "@/components/admin-settings/settings-constants";
import { normalizePrivateSetting } from "@/components/admin-settings/settings-normalize";
import { validateStorageDraft } from "@/lib/storage-vendor-fields";
import type { AdminSettings } from "@/services/api/admin";

import { StorageSettingsSection } from "../settings/storage/storage-settings-section";
import { StorageVendorPicker } from "../settings/storage/storage-vendor-picker";
import { useStorageSettings } from "../settings/storage/use-storage-settings";
import { useStorageVendorSelection } from "../settings/storage/use-storage-vendor-selection";
import { useSystemSettings } from "../settings/use-system-settings";

export function StorageSettingsView() {
    const { message } = App.useApp();
    const [form] = Form.useForm<AdminSettings>();
    const system = useSystemSettings(form);
    const storage = useStorageSettings({ form, onSettingsChange: system.applySettings });
    const vendorSelection = useStorageVendorSelection(form, system.settings);

    const saveStorageSettings = async () => {
        const values = normalizePrivateSetting(form.getFieldValue("private")).storage;
        const error = validateStorageDraft(values, vendorSelection.activeVendor);
        if (error) {
            message.error(error);
            return;
        }
        await system.saveSettings("storage");
        storage.invalidateConnectionTest();
    };

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap>
                        <Flex align="center" gap={8}>
                            <Typography.Title level={5} className="!mb-0">
                                存储设置
                            </Typography.Title>
                            <Tooltip title="保存后影响后续写入。历史文件按写入时的位置快照读取，不跟随当前配置。账号配额在「运行时配额」页。">
                                <QuestionCircleOutlined className="cursor-help text-stone-400" aria-label="说明" />
                            </Tooltip>
                        </Flex>
                        <Space wrap>
                            <Button type="primary" icon={<SaveOutlined />} loading={system.isSaving} onClick={() => void saveStorageSettings()}>
                                保存存储设置
                            </Button>
                        </Space>
                    </Flex>
                </Card>

                <Card variant="borderless">
                    <Flex vertical gap={16}>
                        <StorageVendorPicker
                            activeVendor={vendorSelection.activeVendor}
                            configuredVendor={vendorSelection.configuredVendor}
                            onSelectVendor={(vendor) => {
                                vendorSelection.selectVendor(vendor);
                                storage.invalidateConnectionTest();
                            }}
                        />
                        <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false} component="div">
                            <StorageSettingsSection
                                form={form}
                                storage={storage}
                                activeVendor={vendorSelection.activeVendor}
                                storageProviders={vendorSelection.providers}
                            />
                        </Form>
                    </Flex>
                </Card>
            </Flex>
        </main>
    );
}