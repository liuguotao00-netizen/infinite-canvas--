"use client";

import { App, Button, Card, Space, Switch, Typography } from "antd";
import { useEffect, useState } from "react";

import { fetchAdminFeatureAvailability, saveAdminFeatureAvailability, type FeatureAvailability } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const emptyFeatures: FeatureAvailability = {
    customChannelsEnabled: true,
    creditsEnabled: true,
};

function featureState(features: FeatureAvailability): FeatureAvailability {
    return {
        customChannelsEnabled: features.customChannelsEnabled,
        creditsEnabled: features.creditsEnabled,
    };
}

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
                if (active) setFeatures(featureState(next));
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
            setFeatures(featureState(next));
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
                    创作端读取系统渠道 model-catalog。自定义渠道和算力计费关闭后，对应请求会被拒绝。
                </Typography.Paragraph>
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
