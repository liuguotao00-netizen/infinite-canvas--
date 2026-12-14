"use client";

import { SaveOutlined } from "@ant-design/icons";
import { Button, Flex, Form, Segmented, Space } from "antd";

import { JsonEditorPanel, JsonEditorStatus } from "@/components/admin-settings/json-editor-panel";
import { emptySettings } from "@/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/services/api/admin";

import { PublicModelSection } from "./public-model-section";
import { usePublicSettings } from "./use-public-settings";

export function PublicSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const settings = usePublicSettings(form);
    const { editorMode, toggleMode, jsonText, setJsonText, channels, isSaving, saveSettings, formatJson } = settings;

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
                        {editorMode === "json" ? <JsonEditorStatus value={jsonText} onFormat={formatJson} /> : null}
                        <Button type="primary" icon={<SaveOutlined />} loading={isSaving} onClick={() => void saveSettings()}>
                            保存公开配置
                        </Button>
                    </Space>
                </Flex>

                {editorMode === "json" ? (
                    <JsonEditorPanel value={jsonText} onChange={setJsonText} />
                ) : (
                    <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                        <PublicModelSection channels={channels} />
                    </Form>
                )}
            </Flex>
        </main>
    );
}
