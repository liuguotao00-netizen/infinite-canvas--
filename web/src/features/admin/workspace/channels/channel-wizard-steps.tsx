import { ArrowLeft, ExternalLink, Plus, RefreshCw, Search } from "lucide-react";
import { Button, Checkbox, Input, Segmented, Select, Spin, Tag, Typography } from "antd";
import { useMemo, useState } from "react";

import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import { ADMIN_CAPABILITY_OPTIONS } from "@/features/admin/lib/capability-labels";
import type { AdminChannelModelBindableProtocol } from "@/features/admin/services/channel-models";

import {
    CHANNEL_VENDOR_PRESETS,
    inferVendorModelDefault,
    type ChannelModelCapability,
    type ChannelVendorCategory,
    type ChannelVendorPreset,
} from "./channel-vendor-presets";

export type WizardModelCandidate = {
    id: string;
    capability: ChannelModelCapability;
    protocol: string;
    source: "remote" | "manual";
    checked: boolean;
    alreadyExists?: boolean;
    existingEnabled?: boolean;
    existingUnconfigured?: boolean;
    importError?: string;
};

const CAPABILITY_OPTIONS = ADMIN_CAPABILITY_OPTIONS;

/** 向导第 1 步：搜索与选择提供商（点选卡片直接进入第 2 步）。 */
export function ChannelWizardStep1Picker({
    onSelect,
}: {
    onSelect: (vendor: ChannelVendorPreset) => void;
}) {
    const [category, setCategory] = useState<ChannelVendorCategory>("official");
    const [keyword, setKeyword] = useState("");

    const counts = useMemo(() => {
        let official = 0;
        let gateway = 0;
        for (const item of CHANNEL_VENDOR_PRESETS) {
            if (item.category === "official") official += 1;
            else if (item.category === "gateway") gateway += 1;
        }
        return { official, gateway };
    }, []);

    const visible = useMemo(() => {
        const q = keyword.trim().toLowerCase();
        return CHANNEL_VENDOR_PRESETS.filter((item) => {
            if (!q && item.category !== category) return false;
            if (!q) return true;
            return `${item.name} ${item.id} ${item.description} ${item.baseUrl}`.toLowerCase().includes(q);
        });
    }, [category, keyword]);

    return (
        <div className="space-y-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2.5">
                <Input
                    allowClear
                    prefix={<Search size={14} className="text-[var(--ant-color-text-quaternary)]" />}
                    placeholder="搜索厂商名称、模型系列或接口地址…"
                    value={keyword}
                    onChange={(event) => setKeyword(event.target.value)}
                    className="min-w-[220px] flex-1"
                />
                <Segmented<ChannelVendorCategory>
                    value={category}
                    onChange={(next) => {
                        setCategory(next);
                        setKeyword("");
                    }}
                    options={[
                        { value: "official", label: `官方直连 (${counts.official})` },
                        { value: "gateway", label: `聚合网关 (${counts.gateway})` },
                        { value: "custom", label: "自定义" },
                    ]}
                />
            </div>

            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                {visible.map((vendor) => (
                    <button
                        key={vendor.id}
                        type="button"
                        onClick={() => onSelect(vendor)}
                        className="flex items-start gap-3 rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] p-3 text-left transition-colors hover:border-[var(--ant-color-primary-border-hover)] hover:bg-[var(--ant-color-fill-tertiary)]"
                    >
                        <AdminProtocolIcon id={vendor.id} name={vendor.name} size="md" />
                        <div className="min-w-0 flex-1">
                            <div className="flex items-center justify-between gap-2">
                                <span className="truncate text-[13px] font-semibold text-[var(--ant-color-text)]">{vendor.name}</span>
                                <span className="shrink-0 rounded border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-bg-container)] px-1.5 py-0.5 text-[10.5px] text-[var(--ant-color-text-tertiary)]">
                                    {vendor.authMode === "aksk"
                                        ? "双密钥签名"
                                        : vendor.authMode === "bridge"
                                          ? "Comfy Bridge"
                                          : vendor.authMode === "none"
                                            ? "免密钥"
                                            : vendor.supportsFetchModels
                                              ? "支持 /models"
                                              : "API Key"}
                                </span>
                            </div>
                            <div className="mt-0.5 truncate text-xs text-[var(--ant-color-text-secondary)]">{vendor.description}</div>
                            <div className="mt-1 truncate font-mono text-[11px] text-[var(--ant-color-text-tertiary)]">
                                {vendor.baseUrl || "手动配置任意接口地址"}
                            </div>
                        </div>
                    </button>
                ))}
                {visible.length === 0 ? (
                    <div className="col-span-full py-10 text-center text-xs text-[var(--ant-color-text-tertiary)]">
                        未找到匹配的提供商，可切换到「自定义」手动创建
                    </div>
                ) : null}
            </div>
        </div>
    );
}

/** 向导第 3 步：获取上游 /models + 手动添加模型并批量勾选入库。 */
export function ChannelWizardStep3Models({
    vendor,
    channelName,
    baseUrl,
    canFetchRemote,
    models,
    bindableProtocols,
    loading,
    fetchError,
    onBackToStep2,
    onRefetch,
    onGoToModels,
    onChangeModels,
}: {
    vendor: ChannelVendorPreset;
    channelName: string;
    baseUrl: string;
    canFetchRemote: boolean;
    models: WizardModelCandidate[];
    bindableProtocols: AdminChannelModelBindableProtocol[];
    loading: boolean;
    fetchError: string;
    onBackToStep2: () => void;
    onRefetch: () => void;
    onGoToModels?: () => void;
    onChangeModels: (next: WizardModelCandidate[]) => void;
}) {
    const [keyword, setKeyword] = useState("");
    const [capFilter, setCapFilter] = useState<"all" | ChannelModelCapability>("all");
    const [statusFilter, setStatusFilter] = useState<"new" | "all">("new");
    const [manualId, setManualId] = useState("");

    const stats = useMemo(() => {
        let newCount = 0;
        let existingCount = 0;
        let enabledCount = 0;
        for (const item of models) {
            if (item.alreadyExists) {
                existingCount += 1;
                if (item.existingEnabled) enabledCount += 1;
            } else {
                newCount += 1;
            }
        }
        return { newCount, existingCount, enabledCount };
    }, [models]);

    // 当全部模型均已在库时自动展示「全部」，避免默认空白造成误解；一旦有待添加新模型则尊重用户切换。
    const effectiveStatusFilter: "new" | "all" = stats.newCount === 0 ? "all" : statusFilter;

    const protocolOptionsByCap = useMemo(() => {
        const grouped: Record<ChannelModelCapability, Array<{ value: string; label: string }>> = {
            text: [],
            image: [],
            video: [],
            audio: [],
        };
        const labelMap = new Map<string, string>();
        for (const p of bindableProtocols) {
            const display = p.label ? `${p.label} (${p.providerId})` : p.providerId;
            labelMap.set(p.providerId, p.label || p.providerId);
            for (const cap of p.capabilities || []) {
                if (cap === "text" || cap === "image" || cap === "video" || cap === "audio") {
                    grouped[cap].push({ value: p.providerId, label: display });
                }
            }
        }
        return { grouped, labelMap };
    }, [bindableProtocols]);

    const resolveValidProtocol = (cap: ChannelModelCapability, preferred: string): string => {
        const list = protocolOptionsByCap.grouped[cap];
        if (!list.length) return preferred;
        if (list.some((opt) => opt.value === preferred)) return preferred;
        return list[0].value;
    };

    const visible = useMemo(() => {
        const q = keyword.trim().toLowerCase();
        return models.filter((item) => {
            if (effectiveStatusFilter === "new" && item.alreadyExists) return false;
            if (capFilter !== "all" && item.capability !== capFilter) return false;
            if (!q) return true;
            const protoLabel = protocolOptionsByCap.labelMap.get(item.protocol) || "";
            return `${item.id} ${item.protocol} ${protoLabel}`.toLowerCase().includes(q);
        });
    }, [capFilter, effectiveStatusFilter, keyword, models, protocolOptionsByCap.labelMap]);

    const selectableVisible = useMemo(() => visible.filter((item) => !item.alreadyExists), [visible]);
    const allVisibleChecked = selectableVisible.length > 0 && selectableVisible.every((item) => item.checked);

    const handleToggleVisible = () => {
        const visibleSet = new Set(selectableVisible.map((item) => item.id));
        onChangeModels(
            models.map((item) => (visibleSet.has(item.id) ? { ...item, checked: !allVisibleChecked } : item)),
        );
    };

    const handleAddManual = () => {
        const id = manualId.trim();
        if (!id) return;
        const existingIndex = models.findIndex((item) => item.id.toLowerCase() === id.toLowerCase());
        if (existingIndex >= 0) {
            if (!models[existingIndex].alreadyExists) {
                const copy = [...models];
                copy[existingIndex] = { ...copy[existingIndex], checked: true };
                onChangeModels(copy);
            }
        } else {
            const inferred = inferVendorModelDefault(id, vendor, baseUrl);
            const protocol = resolveValidProtocol(inferred.capability, inferred.protocol);
            onChangeModels([
                {
                    id,
                    capability: inferred.capability,
                    protocol,
                    source: "manual",
                    checked: true,
                },
                ...models,
            ]);
            setStatusFilter("new");
        }
        setManualId("");
    };

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-3">
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2.5 rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] px-3.5 py-2.5">
                <div className="flex min-w-0 items-center gap-2.5">
                    <AdminProtocolIcon id={vendor.id} name={channelName || vendor.name} size="md" />
                    <div className="min-w-0">
                        <div className="flex items-center gap-2">
                            <span className="truncate text-[13.5px] font-semibold">{channelName}</span>
                            <Tag color="success" className="!m-0">
                                渠道已就绪
                            </Tag>
                        </div>
                        <div className="truncate font-mono text-xs text-[var(--ant-color-text-tertiary)]">{baseUrl}</div>
                    </div>
                </div>
                <div className="flex items-center gap-1.5">
                    <Button size="small" icon={<ArrowLeft size={13} />} onClick={onBackToStep2}>
                        修改凭据
                    </Button>
                    {canFetchRemote ? (
                        <Button size="small" icon={<RefreshCw size={13} />} loading={loading} onClick={onRefetch}>
                            拉取 /models
                        </Button>
                    ) : null}
                </div>
            </div>

            {fetchError ? (
                <div className="shrink-0 rounded-md border border-[var(--ant-color-warning-border)] bg-[var(--ant-color-warning-bg)] px-3 py-2 text-xs text-[var(--ant-color-warning-text)]">
                    未能从上游拉取 /models（{fetchError}），可在下方直接输入模型 ID 添加或返回修改凭据。
                </div>
            ) : null}

            {!loading && stats.existingCount > 0 && stats.newCount === 0 ? (
                <div className="flex shrink-0 flex-wrap items-center justify-between gap-2.5 rounded-md border border-[var(--ant-color-info-border)] bg-[var(--ant-color-info-bg)] px-3 py-2 text-xs text-[var(--ant-color-text)]">
                    <span>
                        上游返回的 <strong>{stats.existingCount}</strong> 个模型已全部在当前渠道库存中（已启用{" "}
                        <strong>{stats.enabledCount}</strong> 个，待配置/未启用{" "}
                        <strong>{stats.existingCount - stats.enabledCount}</strong> 个），无需重复导入。
                    </span>
                    {onGoToModels ? (
                        <Button size="small" type="primary" ghost icon={<ExternalLink size={12} />} onClick={onGoToModels}>
                            前往模型管理配置
                        </Button>
                    ) : null}
                </div>
            ) : null}

            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2">
                <Input
                    size="small"
                    allowClear
                    prefix={<Search size={13} className="text-[var(--ant-color-text-quaternary)]" />}
                    placeholder="筛选模型 ID 或协议…"
                    value={keyword}
                    onChange={(event) => setKeyword(event.target.value)}
                    className="min-w-[160px] flex-1"
                />
                {stats.existingCount > 0 && stats.newCount > 0 ? (
                    <Segmented<"new" | "all">
                        size="small"
                        value={effectiveStatusFilter}
                        onChange={(next) => setStatusFilter(next)}
                        options={[
                            { value: "new", label: `未添加 (${stats.newCount})` },
                            { value: "all", label: `全部 (${models.length})` },
                        ]}
                    />
                ) : null}
                <Segmented<"all" | ChannelModelCapability>
                    size="small"
                    value={capFilter}
                    onChange={(next) => setCapFilter(next)}
                    options={[
                        { value: "all", label: "全部" },
                        { value: "text", label: "文本" },
                        { value: "image", label: "图片" },
                        { value: "video", label: "视频" },
                        { value: "audio", label: "音频" },
                    ]}
                />
                {stats.newCount > 0 ? (
                    <Button size="small" onClick={handleToggleVisible} disabled={selectableVisible.length === 0}>
                        {allVisibleChecked ? "取消全选" : "全选当前"}
                    </Button>
                ) : null}
            </div>

            {loading ? (
                <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 rounded-lg border border-[var(--ant-color-border-secondary)] py-12">
                    <Spin size="small" />
                    <Typography.Text type="secondary" className="text-xs">
                        正在从上游读取模型目录并自动匹配调用协议…
                    </Typography.Text>
                </div>
            ) : (
                <div className="min-h-0 flex-1 divide-y divide-[var(--ant-color-border-secondary)] overflow-y-auto rounded-lg border border-[var(--ant-color-border-secondary)]">
                    {visible.length > 0 ? (
                        visible.map((item) => {
                            const capOptions = protocolOptionsByCap.grouped[item.capability] || [];
                            const mergedProtoOptions =
                                item.protocol && !capOptions.some((opt) => opt.value === item.protocol)
                                    ? [{ value: item.protocol, label: item.protocol }, ...capOptions]
                                    : capOptions;

                            return (
                                <div
                                    key={item.id}
                                    className={`grid grid-cols-[24px_minmax(0,1.35fr)_84px_minmax(0,1.15fr)] items-center gap-2.5 px-3 py-2 text-xs transition-colors ${
                                        item.checked
                                            ? "bg-[var(--ant-color-primary-bg)]/45"
                                            : item.alreadyExists
                                              ? "opacity-75"
                                              : "hover:bg-[var(--ant-color-fill-quaternary)]"
                                    }`}
                                >
                                    <Checkbox
                                        checked={item.checked}
                                        disabled={item.alreadyExists}
                                        onChange={(event) =>
                                            onChangeModels(
                                                models.map((m) =>
                                                    m.id === item.id ? { ...m, checked: event.target.checked } : m,
                                                ),
                                            )
                                        }
                                    />
                                    <div className="min-w-0">
                                        <div className="flex flex-wrap items-center gap-1.5">
                                            <span
                                                className="truncate font-mono text-[12.5px] font-medium text-[var(--ant-color-text)]"
                                                title={item.id}
                                            >
                                                {item.id}
                                            </span>
                                            {item.alreadyExists ? (
                                                item.existingUnconfigured ? (
                                                    <Tag color="warning" className="!m-0 text-[10.5px]">
                                                        已在库 · 待配协议
                                                    </Tag>
                                                ) : item.existingEnabled ? (
                                                    <Tag color="success" className="!m-0 text-[10.5px]">
                                                        已在库 · 已启用
                                                    </Tag>
                                                ) : (
                                                    <Tag className="!m-0 text-[10.5px]">已在库 · 未启用</Tag>
                                                )
                                            ) : null}
                                        </div>
                                        <div className="text-[11px] text-[var(--ant-color-text-tertiary)]">
                                            {item.source === "remote" ? "来自上游 /models" : "手动添加"}
                                        </div>
                                        {item.importError ? (
                                            <div
                                                className="mt-0.5 truncate text-[11px] text-[var(--ant-color-error)]"
                                                title={item.importError}
                                            >
                                                导入失败：{item.importError}
                                            </div>
                                        ) : null}
                                    </div>
                                    {item.alreadyExists && item.existingUnconfigured ? (
                                        <span className="text-[11.5px] text-[var(--ant-color-text-tertiary)]">未分类</span>
                                    ) : (
                                        <Select<ChannelModelCapability>
                                            size="small"
                                            disabled={item.alreadyExists}
                                            value={item.capability}
                                            options={CAPABILITY_OPTIONS}
                                            onChange={(nextCap) => {
                                                const preferred =
                                                    vendor.defaultProtocols[nextCap] ||
                                                    inferVendorModelDefault(item.id, vendor, baseUrl).protocol;
                                                const nextProto = resolveValidProtocol(nextCap, preferred);
                                                onChangeModels(
                                                    models.map((m) =>
                                                        m.id === item.id
                                                            ? { ...m, capability: nextCap, protocol: nextProto }
                                                            : m,
                                                    ),
                                                );
                                            }}
                                        />
                                    )}
                                    {item.alreadyExists ? (
                                        <div
                                            className="truncate font-mono text-[11.5px] text-[var(--ant-color-text-secondary)]"
                                            title={item.protocol || "未绑定协议"}
                                        >
                                            {item.existingUnconfigured
                                                ? "在模型管理绑定协议"
                                                : protocolOptionsByCap.labelMap.get(item.protocol) || item.protocol}
                                        </div>
                                    ) : (
                                        <Select<string>
                                            size="small"
                                            showSearch
                                            optionFilterProp="label"
                                            value={item.protocol}
                                            options={mergedProtoOptions}
                                            onChange={(nextProto) =>
                                                onChangeModels(
                                                    models.map((m) =>
                                                        m.id === item.id ? { ...m, protocol: nextProto } : m,
                                                    ),
                                                )
                                            }
                                            className="w-full"
                                        />
                                    )}
                                </div>
                            );
                        })
                    ) : (
                        <div className="flex h-full min-h-[180px] items-center justify-center px-4 text-center text-xs text-[var(--ant-color-text-tertiary)]">
                            暂无匹配的候选模型，可点击右上角「拉取 /models」或在下方直接输入模型 ID 回车添加
                        </div>
                    )}
                </div>
            )}

            <div className="flex shrink-0 items-center gap-2 pt-0.5">
                <Input
                    size="small"
                    value={manualId}
                    onChange={(event) => setManualId(event.target.value)}
                    onPressEnter={(event) => {
                        event.preventDefault();
                        handleAddManual();
                    }}
                    placeholder="输入任意新模型 ID（如 qwen-image-3.5 / sora-2），回车加入列表…"
                    className="flex-1 font-mono text-xs"
                />
                <Button size="small" icon={<Plus size={13} />} onClick={handleAddManual}>
                    添加模型
                </Button>
            </div>
        </div>
    );
}
