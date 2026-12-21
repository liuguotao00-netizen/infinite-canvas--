"use client";

import { PlusOutlined } from "@ant-design/icons";
import { Alert, Button, Flex, Form, Segmented, Space } from "antd";

import { JsonEditorPanel, JsonEditorStatus } from "@/features/admin/components/admin-settings/json-editor-panel";
import { emptySettings, type EditorMode } from "@/features/admin/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/features/admin";

import { ChannelSettingsSection } from "../settings/channels/channel-settings-section";
import { useChannelSettings } from "../settings/channels/use-channel-settings";
import { useSystemSettings } from "../settings/use-system-settings";

export function ChannelSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const system = useSystemSettings(form);
    const channels = useChannelSettings({ form, settings: system.settings, onSettingsChange: system.applySettings });
    const showJsonEditor = system.editorMode === "json";

    return (
        <Flex vertical gap={16}>
            {system.loadError ? (
                <Alert
                    type="error"
                    showIcon
                    message="读取设置失败"
                    description={system.loadError}
                    action={<Button size="small" onClick={() => void system.loadSettings()}>重试</Button>}
                />
            ) : null}
            <Flex justify="space-between" align="center" gap={16} wrap>
                <Segmented
                    value={system.editorMode}
                    onChange={(value) => system.toggleMode(value as EditorMode)}
                    options={[
                        { label: "可视化编辑", value: "visual" },
                        { label: "手动编辑 JSON", value: "json" },
                    ]}
                />
                <Space>
                    {showJsonEditor ? (
                        <JsonEditorStatus value={system.jsonText} onFormat={system.formatJson} />
                    ) : (
                        <Button type="primary" icon={<PlusOutlined />} onClick={() => channels.openChannelDrawer(null)}>
                            新增渠道
                        </Button>
                    )}
                </Space>
            </Flex>

            {showJsonEditor ? <JsonEditorPanel value={system.jsonText} onChange={system.setJsonText} /> : null}

            <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false} className={showJsonEditor ? "hidden" : undefined} aria-hidden={showJsonEditor}>
                <ChannelSettingsSection state={channels} form={form} />
            </Form>
        </Flex>
    );
}
