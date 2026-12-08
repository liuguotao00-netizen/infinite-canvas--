"use client";

import { PlusOutlined } from "@ant-design/icons";
import { Button, Card, Flex, Form, Segmented } from "antd";

import { JsonEditorPanel, JsonEditorStatus } from "@/components/admin-settings/json-editor-panel";
import { emptySettings, type EditorMode } from "@/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/services/api/admin";

import { ChannelSettingsSection } from "../settings/channels/channel-settings-section";
import { useChannelSettings } from "../settings/channels/use-channel-settings";
import { useSystemSettings } from "../settings/use-system-settings";

export function ChannelSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const system = useSystemSettings(form);
    const channels = useChannelSettings({ form, settings: system.settings, onSettingsChange: system.applySettings });
    const showJsonEditor = system.editorMode === "json";

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap style={{ marginBottom: 16 }}>
                        <Segmented
                            value={system.editorMode}
                            onChange={(value) => system.toggleMode(value as EditorMode)}
                            options={[
                                { label: "可视化编辑", value: "visual" },
                                { label: "手动编辑 JSON", value: "json" },
                            ]}
                        />
                        {showJsonEditor ? (
                            <JsonEditorStatus value={system.jsonText} onFormat={system.formatJson} />
                        ) : (
                            <Button type="primary" icon={<PlusOutlined />} onClick={() => channels.openChannelDrawer(null)}>
                                新增渠道
                            </Button>
                        )}
                    </Flex>

                    {showJsonEditor ? <JsonEditorPanel value={system.jsonText} onChange={system.setJsonText} /> : null}

                    <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false} className={showJsonEditor ? "hidden" : undefined} aria-hidden={showJsonEditor}>
                        <ChannelSettingsSection state={channels} form={form} />
                    </Form>
                </Card>
            </Flex>
        </main>
    );
}