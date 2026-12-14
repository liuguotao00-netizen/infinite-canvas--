"use client";

import { SaveOutlined } from "@ant-design/icons";
import { App, Button, Flex, Form, Segmented, Space } from "antd";
import { useEffect, useState } from "react";

import { JsonEditorPanel, JsonEditorStatus } from "@/components/admin-settings/json-editor-panel";
import { emptySmsAuth } from "@/components/admin-settings/sms-auth-defaults";
import { emptySettings, type EditorMode } from "@/components/admin-settings/settings-constants";
import { normalizeSettings } from "@/components/admin-settings/settings-normalize";
import { fetchAdminSettings, type AdminSettings } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

import { SmsSettingsSection } from "../settings/sms/sms-settings-section";
import { useSmsSettings } from "../settings/sms/use-sms-settings";

export function SmsLoginSettingsView() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [settings, setSettings] = useState<AdminSettings>(emptySettings);
    const [editorMode, setEditorMode] = useState<EditorMode>("visual");
    const sms = useSmsSettings({
        token,
        settings,
        applySettings: (next) => setSettings(next),
    });

    useEffect(() => {
        if (!token) return;
        void fetchAdminSettings(token)
            .then((value) => setSettings(normalizeSettings(value)))
            .catch((error) => message.error(error instanceof Error ? error.message : "读取短信设置失败"));
    }, [message, token]);

    const showJsonEditor = editorMode === "json";

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Flex justify="space-between" align="center" gap={16} wrap>
                    <Segmented
                        value={editorMode}
                        onChange={(value) => setEditorMode(sms.toggleMode(value as EditorMode, editorMode))}
                        options={[
                            { label: "可视化编辑", value: "visual" },
                            { label: "手动编辑 JSON", value: "json" },
                        ]}
                    />
                    <Space>
                        {showJsonEditor ? <JsonEditorStatus value={sms.jsonText} onFormat={sms.formatJson} /> : null}
                        <Button type="primary" icon={<SaveOutlined />} loading={sms.isSaving} onClick={() => void sms.save(editorMode)}>
                            保存短信设置
                        </Button>
                    </Space>
                </Flex>

                {showJsonEditor ? <JsonEditorPanel value={sms.jsonText} onChange={sms.setJsonText} /> : null}

                <Form
                    form={sms.smsForm}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={{ enabled: false, sms: emptySmsAuth() }}
                    className={showJsonEditor ? "hidden" : undefined}
                    aria-hidden={showJsonEditor}
                >
                    <SmsSettingsSection />
                </Form>
            </Flex>
        </main>
    );
}
