"use client";

import { App, Button, Card, Space, Switch, Typography } from "antd";
import { useEffect, useState } from "react";

import { fetchAdminFeatureAvailability, saveAdminFeatureAvailability, type FeatureAvailability } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const emptyFeatures: FeatureAvailability = {
    frontendModelsEnabled: false,
    customChannelsEnabled: true,
    creditsEnabled: true,
};

export default function AdminFeaturesPage() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [features, setFeatures] = useState<FeatureAvailability>(emptyFeatures);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        if (!token) return;
        let active = true;
        void fetchAdminFeatureAvailability(token)
            .then(({ features: next }) => {
                if (active) setFeatures(next);
            })
            .catch((error) => {
                if (active) message.error(error instanceof Error ? error.message : "读取功能开关失败");
            })
            .finally(() => {
                if (active) setLoading(false);
            });
        return () => {
            active = false;
        };
    }, [message, token]);

    const save = async () => {
        if (!token) return;
        setSaving(true);
        try {
            const { features: next } = await saveAdminFeatureAvailability(token, features);
            setFeatures(next);
            message.success("功能开关已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存功能开关失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <Card title="功能开关" style={{ maxWidth: 720 }}>
            <Space direction="vertical" size={16} style={{ width: "100%" }}>
                <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
                    默认关闭「前台模型」：创作端与影策一致，读取系统渠道 model-catalog 及整包 capabilityConfig。开启后改为逻辑模型目录。自定义渠道和算力计费关闭后，对应请求会被拒绝。
                </Typography.Paragraph>
                <label style={{ display: "flex", justifyContent: "space-between", gap: 16 }}>
                    <span>前台模型</span>
                    <Switch checked={features.frontendModelsEnabled} disabled={loading || saving} onChange={(checked) => setFeatures((current) => ({ ...current, frontendModelsEnabled: checked }))} />
                </label>
                <label style={{ display: "flex", justifyContent: "space-between", gap: 16 }}>
                    <span>自定义渠道</span>
                    <Switch checked={features.customChannelsEnabled} disabled={loading || saving} onChange={(checked) => setFeatures((current) => ({ ...current, customChannelsEnabled: checked }))} />
                </label>
                <label style={{ display: "flex", justifyContent: "space-between", gap: 16 }}>
                    <span>算力计费</span>
                    <Switch checked={features.creditsEnabled} disabled={loading || saving} onChange={(checked) => setFeatures((current) => ({ ...current, creditsEnabled: checked }))} />
                </label>
                <Button type="primary" loading={saving} disabled={loading || !token} onClick={() => void save()}>
                    保存
                </Button>
            </Space>
        </Card>
    );
}
