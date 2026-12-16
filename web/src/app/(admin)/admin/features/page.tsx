"use client";

import { App, Button, Skeleton, Switch } from "antd";
import { AlertTriangle, ArrowUpRight, Boxes, Coins, CornerDownRight, PlugZap, RadioTower, RefreshCw, ShieldCheck, Wallet } from "lucide-react";
import Link from "@/lib/rr-compat/link";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";

import { fetchAdminFeatureAvailability, saveAdminFeatureAvailability, type FeatureAvailability } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

import "./features-panel.css";

type FeatureKey =
    | "customChannelsEnabled"
    | "creditsEnabled"
    | "frontendModelsEnabled"
    | "pluginCenterEnabled"
    | "systemPluginsVisibleToUsers";

type FeatureRow = {
    key: FeatureKey;
    title: string;
    location: string;
    description: string;
    icon: ReactNode;
    children?: FeatureRow[];
};

const modelFeatureRows: FeatureRow[] = [
    {
        key: "customChannelsEnabled",
        title: "自定义渠道",
        location: "设置 · 渠道",
        description: "允许用户添加自己的模型渠道和 API Key。",
        icon: <RadioTower className="size-4" aria-hidden="true" />,
    },
    {
        key: "creditsEnabled",
        title: "算力计费",
        location: "账户菜单 · 算力",
        description: "关闭后新任务不再扣算力，已有余额和流水保留。",
        icon: <Coins className="size-4" aria-hidden="true" />,
    },
];

const pluginFeatureRows: FeatureRow[] = [
    {
        key: "pluginCenterEnabled",
        title: "插件中心",
        location: "侧栏 · 插件",
        description: "关闭后隐藏入口，用户不能调用插件。",
        icon: <PlugZap className="size-4" aria-hidden="true" />,
        children: [
            {
                key: "systemPluginsVisibleToUsers",
                title: "系统插件可见",
                location: "插件中心内",
                description: "向普通用户展示系统协议插件和管理员上传的插件。",
                icon: <ShieldCheck className="size-4" aria-hidden="true" />,
            },
        ],
    },
];

const allFeatureRows = [...modelFeatureRows, ...pluginFeatureRows.flatMap((row) => [row, ...(row.children || [])])];
const parentByKey = new Map(pluginFeatureRows.flatMap((row) => (row.children || []).map((child) => [child.key, row.key] as const)));

const emptyFeatures: FeatureAvailability = {
    customChannelsEnabled: true,
    creditsEnabled: true,
    frontendModelsEnabled: false,
    pluginCenterEnabled: false,
    systemPluginsVisibleToUsers: true,
};

function normalizeFeatures(features: FeatureAvailability): FeatureAvailability {
    return {
        customChannelsEnabled: features.customChannelsEnabled,
        creditsEnabled: features.creditsEnabled,
        frontendModelsEnabled: features.frontendModelsEnabled ?? false,
        pluginCenterEnabled: features.pluginCenterEnabled ?? false,
        systemPluginsVisibleToUsers: features.systemPluginsVisibleToUsers ?? true,
    };
}

function sameFeatures(left: FeatureAvailability, right: FeatureAvailability) {
    return (
        left.customChannelsEnabled === right.customChannelsEnabled &&
        left.creditsEnabled === right.creditsEnabled &&
        left.frontendModelsEnabled === right.frontendModelsEnabled &&
        left.pluginCenterEnabled === right.pluginCenterEnabled &&
        left.systemPluginsVisibleToUsers === right.systemPluginsVisibleToUsers
    );
}

function StatusBadge({ label, tone = "neutral" }: { label: string; tone?: "neutral" | "success" | "warning" }) {
    return <span className={`afp-badge${tone === "neutral" ? "" : ` is-${tone}`}`}>{label}</span>;
}

export default function AdminFeaturesPage() {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [savedFeatures, setSavedFeatures] = useState<FeatureAvailability | null>(null);
    const [draftFeatures, setDraftFeatures] = useState<FeatureAvailability | null>(null);
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [savingKey, setSavingKey] = useState<FeatureKey | null>(null);
    const [loadError, setLoadError] = useState("");
    const [saveError, setSaveError] = useState("");
    const requestVersionRef = useRef(0);
    const saving = savingKey !== null;

    const load = useCallback(
        async (initial = false, announce = false) => {
            if (!token) return;
            const requestVersion = ++requestVersionRef.current;
            if (initial) setLoading(true);
            else setRefreshing(true);
            setLoadError("");
            try {
                const result = await fetchAdminFeatureAvailability(token);
                const value = normalizeFeatures(result.features);
                if (requestVersion !== requestVersionRef.current) return;
                setSavedFeatures(value);
                setDraftFeatures(value);
                setSaveError("");
                if (announce) message.success("已重新读取当前功能状态");
            } catch (error) {
                if (requestVersion !== requestVersionRef.current) return;
                const errorMessage = error instanceof Error ? error.message : "读取功能开放配置失败";
                setLoadError(errorMessage);
                if (!initial) message.error(errorMessage);
            } finally {
                if (requestVersion === requestVersionRef.current) {
                    setLoading(false);
                    setRefreshing(false);
                }
            }
        },
        [message, token],
    );

    useEffect(() => {
        void load(true);
        return () => {
            requestVersionRef.current += 1;
        };
    }, [load]);

    const setFeature = async (key: FeatureKey, enabled: boolean) => {
        if (!token || !savedFeatures || saving || savedFeatures[key] === enabled) return;
        const previous = savedFeatures;
        const expected = { ...savedFeatures, [key]: enabled };
        setDraftFeatures(expected);
        setSavingKey(key);
        setSaveError("");
        try {
            const result = await saveAdminFeatureAvailability(token, expected);
            const value = normalizeFeatures(result.features);
            if (!sameFeatures(value, expected)) {
                throw new Error("服务端返回的功能状态与本次保存内容不一致，请重新读取后核对");
            }
            setSavedFeatures(value);
            setDraftFeatures(value);
            const title = key === "frontendModelsEnabled" ? "模型来源" : allFeatureRows.find((row) => row.key === key)?.title || "功能";
            message.success(
                key === "frontendModelsEnabled"
                    ? `${title}已切换为${enabled ? "前台模型目录" : "系统渠道"}`
                    : `${title}已${enabled ? "开启" : "关闭"}，前台立即生效`,
            );
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : "保存功能开放配置失败";
            setDraftFeatures(previous);
            setSaveError(`${errorMessage}。已恢复修改前状态。`);
            message.error(errorMessage);
        } finally {
            setSavingKey(null);
        }
    };

    const requestFeatureChange = (key: FeatureKey, enabled: boolean) => {
        if (!savedFeatures || saving || savedFeatures[key] === enabled) return;
        if (key === "creditsEnabled" && !enabled) {
            modal.confirm({
                title: "关闭算力计费？",
                content: "保存后新创建的任务和系统渠道请求将不再扣减算力；已经冻结的计费订单仍按原规则结算，已有余额和流水继续保留。",
                okText: "确认关闭",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: () => setFeature(key, false),
            });
            return;
        }
        if (key === "frontendModelsEnabled" && !enabled) {
            modal.confirm({
                title: "关闭前台模型目录？",
                content: "关闭后用户将直接使用系统渠道中配置的模型。已有前台模型配置会保留；重新开启后即可继续使用。",
                okText: "确认关闭",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: () => setFeature(key, false),
            });
            return;
        }
        void setFeature(key, enabled);
    };

    if (loading && !draftFeatures) {
        return (
            <div className="afp" aria-label="正在读取功能开放配置" role="status">
                <div className="afp-command-bar">
                    <Skeleton active title={{ width: 180 }} paragraph={false} />
                </div>
                <div className="afp-group is-loading">
                    <Skeleton active title={{ width: 120 }} paragraph={{ rows: 4 }} />
                </div>
            </div>
        );
    }

    if (!draftFeatures || !savedFeatures) {
        return (
            <div className="afp">
                <div className="afp-load-error" role="alert">
                    <span>
                        <AlertTriangle className="size-5" aria-hidden="true" />
                    </span>
                    <div style={{ flex: 1 }}>
                        <h2>无法读取功能开放配置</h2>
                        <p>{loadError || "当前没有可显示的配置，请稍后重试。"}</p>
                    </div>
                    <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={() => void load(true)}>
                        重新读取
                    </Button>
                </div>
            </div>
        );
    }

    const totalCount = 5;
    const openCount =
        Number(draftFeatures.customChannelsEnabled) +
        Number(draftFeatures.creditsEnabled) +
        Number(draftFeatures.frontendModelsEnabled) +
        Number(draftFeatures.pluginCenterEnabled) +
        Number(draftFeatures.pluginCenterEnabled && draftFeatures.systemPluginsVisibleToUsers);
    const modelOpen =
        Number(draftFeatures.customChannelsEnabled) + Number(draftFeatures.creditsEnabled) + Number(draftFeatures.frontendModelsEnabled);
    const pluginOpen = Number(draftFeatures.pluginCenterEnabled) + Number(draftFeatures.pluginCenterEnabled && draftFeatures.systemPluginsVisibleToUsers);

    return (
        <div className="afp" aria-label="功能开放控制台">
            <div className="afp-command-bar">
                <div className="afp-command-copy" aria-live="polite">
                    <strong>{saving ? "正在保存…" : "切换即保存，前台立即生效"}</strong>
                    <StatusBadge label={`${openCount} / ${totalCount} 已开放`} />
                </div>
                <Button icon={<RefreshCw className="size-4" />} loading={refreshing} disabled={saving} onClick={() => void load(false, true)}>
                    刷新状态
                </Button>
            </div>

            {loadError || saveError ? (
                <div className="afp-inline-alert" role="alert">
                    <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                    <span>{saveError || `${loadError}。页面仍显示上一次成功读取的状态。`}</span>
                </div>
            ) : null}

            <section className="afp-group" aria-labelledby="afp-group-models">
                <header className="afp-group-header">
                    <span className="afp-group-icon">
                        <Wallet className="size-4" aria-hidden="true" />
                    </span>
                    <div className="afp-group-copy">
                        <h2 id="afp-group-models">模型与计费</h2>
                        <p>用户选模型的来源，以及生成是否扣算力</p>
                    </div>
                    <StatusBadge label={`${modelOpen} / 3 已开放`} tone={modelOpen === 3 ? "success" : "neutral"} />
                </header>
                <div className="afp-list">
                    <ModelSourceRow draft={draftFeatures} saving={saving} onChange={requestFeatureChange} />
                    {modelFeatureRows.map((row) => (
                        <FeatureRowView key={row.key} row={row} draft={draftFeatures} savingKey={savingKey} onChange={requestFeatureChange} />
                    ))}
                </div>
            </section>

            <section className="afp-group" aria-labelledby="afp-group-plugins">
                <header className="afp-group-header">
                    <span className="afp-group-icon">
                        <PlugZap className="size-4" aria-hidden="true" />
                    </span>
                    <div className="afp-group-copy">
                        <h2 id="afp-group-plugins">插件开放范围</h2>
                        <p>先开放插件中心，再决定系统插件是否可见</p>
                    </div>
                    <StatusBadge label={`${pluginOpen} / 2 已开放`} tone={pluginOpen === 2 ? "success" : "neutral"} />
                </header>
                <div className="afp-list">
                    {pluginFeatureRows.map((row) => (
                        <div key={row.key} className="afp-tree">
                            <FeatureRowView row={row} draft={draftFeatures} savingKey={savingKey} onChange={requestFeatureChange} />
                            {row.children?.map((child) => (
                                <FeatureRowView key={child.key} row={child} draft={draftFeatures} savingKey={savingKey} onChange={requestFeatureChange} nested />
                            ))}
                        </div>
                    ))}
                </div>
            </section>
        </div>
    );
}

function FeatureRowView({
    row,
    draft,
    savingKey,
    onChange,
    nested = false,
}: {
    row: FeatureRow;
    draft: FeatureAvailability;
    savingKey: FeatureKey | null;
    onChange: (key: FeatureKey, enabled: boolean) => void;
    nested?: boolean;
}) {
    const parentKey = parentByKey.get(row.key);
    const blocked = Boolean(parentKey && !draft[parentKey]);
    const enabled = draft[row.key];
    const parentTitle = parentKey ? allFeatureRows.find((item) => item.key === parentKey)?.title : "";

    return (
        <article id={`admin-feature-${row.key}`} className={`afp-row${nested ? " is-nested" : ""}${blocked ? " is-blocked" : ""}${!enabled || blocked ? " is-off" : ""}`}>
            <div className="afp-row-main">
                {nested ? <CornerDownRight className="afp-row-branch size-4" aria-hidden="true" /> : null}
                <span className="afp-row-icon">{row.icon}</span>
                <div className="afp-row-copy">
                    <div className="afp-row-title">
                        <strong>{row.title}</strong>
                        <span className="afp-location">{row.location}</span>
                    </div>
                    <p>
                        {row.description}
                        {row.key === "pluginCenterEnabled" ? (
                            <Link href="/admin/plugins" className="afp-link">
                                插件管理
                                <ArrowUpRight className="size-3" aria-hidden="true" />
                            </Link>
                        ) : null}
                    </p>
                </div>
            </div>
            <div className="afp-row-control">
                <StatusBadge
                    label={blocked ? `需先开启${parentTitle}` : enabled ? "已开放" : "已关闭"}
                    tone={!blocked && enabled ? "success" : "neutral"}
                />
                <Switch
                    checked={!blocked && enabled}
                    loading={savingKey === row.key}
                    disabled={savingKey !== null || blocked}
                    onChange={(checked) => onChange(row.key, checked)}
                    aria-label={`${row.title}，切换后立即保存`}
                />
            </div>
        </article>
    );
}

function ModelSourceRow({
    draft,
    saving,
    onChange,
}: {
    draft: FeatureAvailability;
    saving: boolean;
    onChange: (key: FeatureKey, enabled: boolean) => void;
}) {
    const options = [
        { value: false, label: "系统渠道" },
        { value: true, label: "前台模型目录" },
    ];
    return (
        <article id="admin-feature-frontendModelsEnabled" className="afp-row">
            <div className="afp-row-main">
                <span className="afp-row-icon">
                    <Boxes className="size-4" aria-hidden="true" />
                </span>
                <div className="afp-row-copy">
                    <div className="afp-row-title">
                        <strong>模型来源</strong>
                        <span className="afp-location">所有模型选择器</span>
                    </div>
                    <p>
                        {draft.frontendModelsEnabled ? "用户只看到前台模型目录中整理过的模型。" : "用户直接选择系统渠道中启用的模型。"}
                        <Link href="/admin/logical-models" className="afp-link">
                            配置前台模型
                            <ArrowUpRight className="size-3" aria-hidden="true" />
                        </Link>
                    </p>
                </div>
            </div>
            <div className="afp-row-control">
                <div className="afp-source" role="radiogroup" aria-label="选择用户模型来源">
                    {options.map((option) => (
                        <button
                            key={option.label}
                            type="button"
                            role="radio"
                            aria-checked={draft.frontendModelsEnabled === option.value}
                            disabled={saving}
                            className={draft.frontendModelsEnabled === option.value ? "is-selected" : undefined}
                            onClick={() => onChange("frontendModelsEnabled", option.value)}
                        >
                            {option.label}
                        </button>
                    ))}
                </div>
            </div>
        </article>
    );
}
