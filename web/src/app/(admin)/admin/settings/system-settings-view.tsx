"use client";

import { SaveOutlined } from "@ant-design/icons";
import { Button, Card, Flex, Form, Segmented, Space, Typography } from "antd";
import { useState } from "react";

import { JsonEditorPanel, JsonEditorStatus } from "@/components/admin-settings/json-editor-panel";
import { emptySettings, type EditorMode } from "@/components/admin-settings/settings-constants";
import { emptySmsAuth } from "@/components/admin-settings/sms-auth-defaults";
import type { AdminSettings } from "@/services/api/admin";

import { BasicSettingsSection } from "./basic/basic-settings-section";
import { SmsSettingsSection } from "./sms/sms-settings-section";
import { useSmsSettings } from "./sms/use-sms-settings";
import { StorageSettingsSection } from "./storage/storage-settings-section";
import { PaymentSettingsSection } from "./payment/payment-settings-section";
import { useSystemSettings, type PrivateSection } from "./use-system-settings";

export function SystemSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const system = useSystemSettings(form);
    const sms = useSmsSettings({ token: system.token, settings: system.settings, applySettings: system.applySettings });
    const { section, setSection, editorMode, toggleMode, jsonText, setJsonText, isSaving, saveSettings, formatJson } = system;

    const [smsEditorMode, setSmsEditorMode] = useState<EditorMode>("visual");

    const activeEditorMode = section === "sms" ? smsEditorMode : editorMode;
    const activeJsonText = section === "sms" ? sms.jsonText : jsonText;
    const setActiveJsonText = section === "sms" ? sms.setJsonText : setJsonText;
    const activeIsSaving = section === "sms" ? sms.isSaving : isSaving;

    const showJsonEditor = activeEditorMode === "json";
    const showMainForm = !showJsonEditor && section !== "sms";
    const showSmsForm = !showJsonEditor && section === "sms";

    const handleToggleMode = (nextMode: EditorMode) => {
        if (section === "sms") {
            const resolved = sms.toggleMode(nextMode, smsEditorMode);
            setSmsEditorMode(resolved);
            return;
        }
        toggleMode(nextMode);
    };

    const handleFormatJson = () => {
        if (section === "sms") {
            sms.formatJson();
            return;
        }
        formatJson();
    };

    const handleSave = () => {
        if (section === "sms") {
            void sms.save(activeEditorMode);
            return;
        }
        void saveSettings();
    };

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
                                { label: "支付设置", value: "payment" },
                            ]}
                        />
                        <Space>
                            <Button type="primary" icon={<SaveOutlined />} loading={activeIsSaving} onClick={handleSave}>
                                    {section === "basic"
                                        ? "保存基础设置"
                                        : section === "sms"
                                          ? "保存短信设置"
                                          : section === "payment"
                                            ? "保存支付设置"
                                            : "保存存储设置"}
                                </Button>
                        </Space>
                    </Flex>
                </Card>

                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap style={{ marginBottom: 16 }}>
                        <Segmented
                            value={activeEditorMode}
                            onChange={(value) => handleToggleMode(value as EditorMode)}
                            options={[
                                { label: "可视化编辑", value: "visual" },
                                { label: "手动编辑 JSON", value: "json" },
                            ]}
                        />
                        {showJsonEditor ? (
                            <JsonEditorStatus value={activeJsonText} onFormat={handleFormatJson} />
                        ) : (
                            <Typography.Text type="secondary">
                                {section === "sms" ? "短信页使用独立表单与专用保存接口" : "这些配置只会在后台保存"}
                            </Typography.Text>
                        )}
                    </Flex>

                    {showJsonEditor ? <JsonEditorPanel value={activeJsonText} onChange={setActiveJsonText} /> : null}

                    {/* 常驻 DOM，避免未挂载时 setFieldsValue 触发 useForm 警告 */}
                    <Form
                        form={sms.smsForm}
                        layout="vertical"
                        requiredMark={false}
                        initialValues={{ enabled: false, sms: emptySmsAuth() }}
                        className={showSmsForm ? undefined : "hidden"}
                        aria-hidden={!showSmsForm}
                    >
                        <SmsSettingsSection />
                    </Form>

                    <Form
                        form={form}
                        layout="vertical"
                        initialValues={emptySettings}
                        requiredMark={false}
                        className={showMainForm ? undefined : "hidden"}
                        aria-hidden={!showMainForm}
                    >
                        {section === "basic" ? (
                            <BasicSettingsSection />
                        ) : section === "storage" ? (
                            <StorageSettingsSection form={form} onSettingsChange={system.applySettings} />
                        ) : section === "payment" ? (
                            <PaymentSettingsSection />
                        ) : null}
                    </Form>
                </Card>
            </Flex>
        </main>
    );
}