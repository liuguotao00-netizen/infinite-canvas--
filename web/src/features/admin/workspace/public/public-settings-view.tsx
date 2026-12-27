import { Save } from "lucide-react";
import { Alert, Button, Flex, Form, Segmented, Space, Spin } from "antd";

import { JsonEditorPanel, JsonEditorStatus } from "@/features/admin/components/admin-settings/json-editor-panel";
import { emptyPublicSettings } from "@/features/admin/components/admin-settings/settings-constants";
import type { AdminPublicSettings } from "@/features/admin";

import { PublicModelSection } from "./public-model-section";
import { usePublicSettings } from "./use-public-settings";

export function PublicSettingsView() {
    const [form] = Form.useForm<AdminPublicSettings>();
    const settings = usePublicSettings(form);
    const { editorMode, toggleMode, jsonText, setJsonText, isLoading, loadError, isSaving, saveSettings, formatJson } = settings;

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                {loadError ? <Alert type="error" showIcon title="读取公开设置失败" description={loadError} /> : null}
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
                        <Button type="primary" icon={<Save size={14} />} loading={isSaving} onClick={() => void saveSettings()}>
                            保存公开配置
                        </Button>
                    </Space>
                </Flex>

                {editorMode === "json" ? (
                    <JsonEditorPanel value={jsonText} onChange={setJsonText} />
                ) : (
                    <Spin spinning={isLoading}>
                        <Form form={form} layout="vertical" initialValues={emptyPublicSettings} requiredMark={false}>
                            <PublicModelSection />
                        </Form>
                    </Spin>
                )}
            </Flex>
        </main>
    );
}
