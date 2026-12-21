"use client";

import { SaveOutlined } from "@ant-design/icons";
import { Alert, Button, Flex, Form, Segmented, Space, Spin } from "antd";

import { JsonEditorPanel, JsonEditorStatus } from "@/features/admin/components/admin-settings/json-editor-panel";
import { emptySettings } from "@/features/admin/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/features/admin";

import { PublicModelSection } from "./public-model-section";
import { usePublicSettings } from "./use-public-settings";

export function PublicSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const settings = usePublicSettings(form);
    const { editorMode, toggleMode, jsonText, setJsonText, isLoading, loadError, isSaving, saveSettings, formatJson } = settings;

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                {loadError ? <Alert type="error" showIcon message="读取公开设置失败" description={loadError} /> : null}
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
                    <Spin spinning={isLoading}>
                        <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                            <PublicModelSection />
                        </Form>
                    </Spin>
                )}
            </Flex>
        </main>
    );
}
