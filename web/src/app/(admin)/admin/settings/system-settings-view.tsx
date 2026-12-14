"use client";

import { SaveOutlined } from "@ant-design/icons";
import { Button, Flex, Form, Segmented, Space } from "antd";

import { JsonEditorPanel, JsonEditorStatus } from "@/components/admin-settings/json-editor-panel";
import { emptySettings } from "@/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/services/api/admin";

import { BasicSettingsSection } from "./basic/basic-settings-section";
import { useSystemSettings } from "./use-system-settings";

export function SystemSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const { editorMode, toggleMode, jsonText, setJsonText, isSaving, saveSettings, formatJson } = useSystemSettings(form);
    const showJsonEditor = editorMode === "json";

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Flex justify="space-between" align="center" gap={16} wrap>
                    <Segmented
                        value={editorMode}
                        onChange={(value) => toggleMode(value as typeof editorMode)}
                        options={[
                            { label: "可视化编辑", value: "visual" },
                            { label: "手动编辑 JSON", value: "json" },
                        ]}
                    />
                    <Space>
                        {showJsonEditor ? <JsonEditorStatus value={jsonText} onFormat={formatJson} /> : null}
                        <Button type="primary" icon={<SaveOutlined />} loading={isSaving} onClick={() => void saveSettings()}>
                            保存登录设置
                        </Button>
                    </Space>
                </Flex>

                {showJsonEditor ? (
                    <JsonEditorPanel value={jsonText} onChange={setJsonText} />
                ) : (
                    <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                        <BasicSettingsSection />
                    </Form>
                )}
            </Flex>
        </main>
    );
}
