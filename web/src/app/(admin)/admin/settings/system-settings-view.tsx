"use client";

import { PlusOutlined, SaveOutlined } from "@ant-design/icons";
import { Button, Card, Flex, Form, Segmented, Space, Typography } from "antd";

import { JsonEditorPanel, JsonEditorStatus } from "@/components/admin-settings/json-editor-panel";
import { emptySettings } from "@/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/services/api/admin";

import { BasicSettingsSection } from "./basic/basic-settings-section";
import { SmsSettingsSection } from "./sms/sms-settings-section";
import { ChannelSettingsSection } from "./channels/channel-settings-section";
import { useChannelSettings } from "./channels/use-channel-settings";
import { StorageSettingsSection } from "./storage/storage-settings-section";
import { useSystemSettings, type PrivateSection } from "./use-system-settings";

export function SystemSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const system = useSystemSettings(form);
    const channels = useChannelSettings({ form, settings: system.settings, onSettingsChange: system.applySettings });
    const { section, setSection, editorMode, toggleMode, jsonText, setJsonText, isSaving, saveSettings, formatJson } = system;

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap>
                        <Segmented
                            value={section}
                            onChange={(value) => setSection(value as PrivateSection)}
                            options={[
                                { label: "基础设置", value: "basic" },
                                { label: "短信登录", value: "sms" },
                                { label: "存储设置", value: "storage" },
                                { label: "渠道设置", value: "channels" },
                            ]}
                        />
                        <Space>
                            {section !== "channels" ? (
                                <Button type="primary" icon={<SaveOutlined />} loading={isSaving} onClick={() => void saveSettings()}>
                                    {section === "basic" ? "保存基础设置" : section === "sms" ? "保存短信设置" : "保存存储设置"}
                                </Button>
                            ) : null}
                        </Space>
                    </Flex>
                </Card>

                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap style={{ marginBottom: 16 }}>
                        <Segmented
                            value={editorMode}
                            onChange={(value) => toggleMode(value as typeof editorMode)}
                            options={[
                                { label: "可视化编辑", value: "visual" },
                                { label: "手动编辑 JSON", value: "json" },
                            ]}
                        />
                        {editorMode === "json" ? (
                            <JsonEditorStatus value={jsonText} onFormat={formatJson} />
                        ) : section === "channels" ? (
                            <Button type="primary" icon={<PlusOutlined />} onClick={() => channels.openChannelDrawer(null)}>
                                新增渠道
                            </Button>
                        ) : (
                            <Typography.Text type="secondary">这些配置只会在后台保存</Typography.Text>
                        )}
                    </Flex>

                    {editorMode === "json" ? (
                        <JsonEditorPanel value={jsonText} onChange={setJsonText} />
                    ) : (
                        <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                            {section === "basic" ? (
                                <BasicSettingsSection />
                            ) : section === "sms" ? (
                                <SmsSettingsSection />
                            ) : section === "storage" ? (
                                <StorageSettingsSection form={form} onSettingsChange={system.applySettings} />
                            ) : (
                                <ChannelSettingsSection state={channels} form={form} />
                            )}
                        </Form>
                    )}
                </Card>
            </Flex>
        </main>
    );
}
