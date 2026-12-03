"use client";

import { SaveOutlined } from "@ant-design/icons";
import { Button, Card, Flex, Form, Segmented, Space, Typography } from "antd";
import { useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";

import { JsonEditorPanel, JsonEditorStatus } from "@/components/admin-settings/json-editor-panel";
import { emptySettings } from "@/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/services/api/admin";

import { PublicModelSection } from "./public-model-section";
import { AnnouncementSection } from "./site/announcement-section";
import { HomeBannerSection } from "./site/home-banner-section";
import { usePublicSettings } from "./use-public-settings";

type PublicSection = "config" | "announcements" | "homeBanners";

function parsePublicSection(value: string | null): PublicSection | null {
    if (value === "config" || value === "announcements" || value === "homeBanners") return value;
    return null;
}

export function PublicSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const settings = usePublicSettings(form);
    const searchParams = useSearchParams();
    const [section, setSection] = useState<PublicSection>(() => parsePublicSection(searchParams.get("section")) ?? "config");

    useEffect(() => {
        const next = parsePublicSection(searchParams.get("section"));
        if (next) setSection(next);
    }, [searchParams]);
    const { token, editorMode, toggleMode, jsonText, setJsonText, channels, modelCosts, setModelCosts, site, setSite, isSaving, saveSettings, formatJson } = settings;

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap>
                        <Segmented
                            value={section}
                            onChange={(value) => setSection(value as PublicSection)}
                            options={[
                                { label: "公开配置", value: "config" },
                                { label: "站点公告", value: "announcements" },
                                { label: "首页走马灯", value: "homeBanners" },
                            ]}
                        />
                        <Space>
                            {section === "config" ? (
                                <Button type="primary" icon={<SaveOutlined />} loading={isSaving} onClick={() => void saveSettings()}>
                                    保存公开配置
                                </Button>
                            ) : null}
                        </Space>
                    </Flex>
                </Card>

                {section === "announcements" ? (
                    <AnnouncementSection token={token} value={site.announcements} onSaved={(announcements) => setSite((current) => ({ ...current, announcements }))} />
                ) : section === "homeBanners" ? (
                    <HomeBannerSection token={token} value={site.homeBanners} onSaved={(homeBanners) => setSite((current) => ({ ...current, homeBanners }))} />
                ) : (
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
                            {editorMode === "json" ? <JsonEditorStatus value={jsonText} onFormat={formatJson} /> : <Typography.Text type="secondary">这些配置会暴露给前端读取</Typography.Text>}
                        </Flex>

                        {editorMode === "json" ? (
                            <JsonEditorPanel value={jsonText} onChange={setJsonText} />
                        ) : (
                            <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                                <PublicModelSection form={form} channels={channels} modelCosts={modelCosts} setModelCosts={setModelCosts} />
                            </Form>
                        )}
                    </Card>
                )}
            </Flex>
        </main>
    );
}
