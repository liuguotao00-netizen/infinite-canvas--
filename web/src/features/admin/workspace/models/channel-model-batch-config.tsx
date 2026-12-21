"use client";

import { Select } from "antd";

import { channelModelProtocolSelectOptions } from "@/features/admin/lib/channel-model-protocol-options";
import type { AdminChannelModelBindableProtocol, AdminChannelModelListItem } from "@/shared/api/channel-models";
import type { AdminCapabilityTemplate } from "@/features/admin/services/api/capability-templates";

import { batchModelGroups, protocolCapabilityLabels, type BatchModelGroupKey } from "./channel-model-batch-edit";

export type BatchGroupSelection = {
    capability?: string;
    protocol?: string;
    capabilityId?: string;
};

type Props = {
    items: AdminChannelModelListItem[];
    selection: Partial<Record<BatchModelGroupKey, BatchGroupSelection>>;
    protocols: AdminChannelModelBindableProtocol[];
    capabilityTemplates: AdminCapabilityTemplate[];
    capabilityError: string;
    saving: boolean;
    protocolLoading: boolean;
    protocolError: string;
    onChange: (key: BatchModelGroupKey, value: BatchGroupSelection) => void;
};

export function ChannelModelBatchConfig({
    items,
    selection,
    protocols,
    capabilityTemplates: savedCapabilities,
    capabilityError,
    saving,
    protocolLoading,
    protocolError,
    onChange,
}: Props) {
    return (
        <div className="space-y-4">
            {batchModelGroups(items).map((group) => {
                const value = selection[group.key] || {};
                const capability = group.key === "unset" ? value.capability : group.key;
                const protocolOptions = channelModelProtocolSelectOptions(protocols, capability).map((option) => {
                    const item = protocols.find((protocol) => protocol.providerId === option.value);
                    const reason = item && !item.enabled ? item.unavailableReason?.trim() || "协议当前不可用" : "";
                    return reason ? { ...option, label: `${option.label}（${reason}）` } : option;
                });
                const templateOptions = savedCapabilities
                    .filter((item) => item.capability === capability)
                    .map((item) => ({ value: item.id, label: item.name }));
                return (
                    <section key={group.key} aria-label={`${group.label}模型配置`} className="space-y-2">
                        <div className="flex items-center gap-3 text-sm font-medium">
                            <span>
                                {group.label}
                                <span className="ml-2 text-xs font-normal text-[var(--ant-color-text-secondary)]">{group.items.length} 个</span>
                            </span>
                            {group.key === "unset" ? (
                                <Select
                                    aria-label="未设置类型的模型类型"
                                    className="w-36"
                                    size="small"
                                    placeholder="选择类型"
                                    value={value.capability}
                                    allowClear
                                    disabled={saving}
                                    options={Object.entries(protocolCapabilityLabels).map(([key, label]) => ({ value: key, label }))}
                                    onChange={(next?: string) => onChange(group.key, { capability: next })}
                                />
                            ) : null}
                        </div>
                        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                            <label className="min-w-0 space-y-1 text-xs text-[var(--ant-color-text-secondary)]">
                                <span>调用协议</span>
                                <Select
                                    aria-label={`${group.label}调用协议`}
                                    className="w-full"
                                    placeholder="不修改"
                                    value={value.protocol}
                                    allowClear
                                    showSearch
                                    optionFilterProp="label"
                                    disabled={saving || !capability || protocolLoading || Boolean(protocolError)}
                                    options={protocolOptions}
                                    onChange={(protocol?: string) => onChange(group.key, { ...value, protocol })}
                                />
                            </label>
                            <label className="min-w-0 space-y-1 text-xs text-[var(--ant-color-text-secondary)]">
                                <span>能力模板</span>
                                <Select
                                    aria-label={`${group.label}能力模板`}
                                    className="w-full"
                                    placeholder={capability === "audio" ? "暂无模板" : "不修改"}
                                    value={value.capabilityId}
                                    allowClear
                                    showSearch
                                    optionFilterProp="label"
                                    disabled={saving || !capability || capability === "audio" || Boolean(capabilityError)}
                                    options={templateOptions}
                                    onChange={(capabilityId?: string) => onChange(group.key, { ...value, capabilityId })}
                                />
                            </label>
                        </div>
                    </section>
                );
            })}
        </div>
    );
}
