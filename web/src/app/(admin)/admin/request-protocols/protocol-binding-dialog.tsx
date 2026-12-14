"use client";

import { Alert, App, Button, Modal, Select } from "antd";
import { useEffect, useState } from "react";

import { shortReleaseDigest } from "@/app/(admin)/admin/request-protocols/protocol-form";
import type { RequestProtocol, RequestProtocolRelease } from "@/services/api/request-protocols";
import {
    listAdminAllChannelModels,
    updateAdminAllChannelModels,
    type AdminChannelModelListItem,
} from "@/services/api/channel-models";
import { useUserStore } from "@/stores/use-user-store";

export function ProtocolBindingDialog({
    item,
    release,
    onClose,
    onSaved,
}: {
    item: RequestProtocol;
    release: RequestProtocolRelease;
    onClose: () => void;
    onSaved: () => Promise<void>;
}) {
    const { message } = App.useApp();
    const token = useUserStore((s) => s.token);
    const [models, setModels] = useState<AdminChannelModelListItem[]>([]);
    const [selected, setSelected] = useState<string[]>([]);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        let active = true;
        void listAdminAllChannelModels(token)
            .then((result) => {
                if (active) setModels(result.models ?? []);
            })
            .catch((cause) => {
                if (active) setError(cause instanceof Error ? cause.message : "读取模型失败");
            })
            .finally(() => {
                if (active) setLoading(false);
            });
        return () => {
            active = false;
        };
    }, [token]);

    const capability = release.manifest.contributes.providers[0]?.capabilities[0];
    const supported = models.filter((model) => !capability || model.capability === capability);
    const alreadyPinned = (model: AdminChannelModelListItem) =>
        model.protocol === item.providerId && (release.sha256 ? model.protocolRelease === release.sha256 : !model.protocolRelease);

    const save = async () => {
        if (saving) return;
        setSaving(true);
        setError("");
        try {
            if (!selected.length || selected.length > 100) throw new Error("请选择 1–100 个模型");
            const chosen = supported.filter((model) => selected.includes(model.id));
            if (chosen.length !== selected.length) throw new Error("所选模型不完整，请刷新后重试");
            const changes: { protocol: string; protocolRelease?: string } = { protocol: item.providerId };
            if (release.sha256) changes.protocolRelease = release.sha256;
            await updateAdminAllChannelModels(
                chosen.map((model) => ({
                    modelId: model.id,
                    priceVersion: model.priceVersion,
                    capabilityVersion: model.capabilityVersion,
                    updatedAt: model.updatedAt,
                    changes,
                })),
                token,
            );
            await onSaved();
            onClose();
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "模型绑定失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <Modal
            open
            title={`绑定请求协议 · ${item.manifest.name} v${release.version}`}
            width={640}
            onCancel={() => {
                if (!saving) onClose();
            }}
            onOk={() => void save()}
            okText="保存模型绑定"
            confirmLoading={saving}
            okButtonProps={{ disabled: loading || !selected.length }}
        >
            <div className="space-y-3">
                <p className="text-sm text-[var(--ant-color-text-secondary)]">
                    为渠道内模型绑定声明式协议；保存后写入 <code>channel_models</code> 表（协议真相源）。
                </p>
                <Select
                    className="w-full"
                    mode="multiple"
                    showSearch
                    optionFilterProp="label"
                    loading={loading}
                    disabled={loading || saving}
                    value={selected}
                    placeholder="选择渠道模型"
                    options={supported.map((model) => ({
                        value: model.id,
                        label: `${model.channelName} · ${model.displayName}${model.protocol === item.providerId ? "（同协议）" : ""}`,
                        disabled: alreadyPinned(model),
                    }))}
                    onChange={setSelected}
                />
                <p className="protocol-hint text-xs">
                    目标：{item.providerId} @ v{release.version}
                    {release.sha256 ? `（${shortReleaseDigest(release.sha256)}）` : ""}
                </p>
                {error && <Alert type="error" showIcon title={error} />}
            </div>
        </Modal>
    );
}