import { App, Button, Skeleton, Switch } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, ArrowUpRight, Boxes, Coins, CornerDownRight, Laptop, PlugZap, RefreshCw, ShieldCheck, Wallet } from "lucide-react";
import { Link } from "react-router";
import { useState, type ReactNode } from "react";

import { fetchAdminFeatureAvailability, saveAdminFeatureAvailability, type FeatureAvailability } from "@/features/admin";
import { adminFeaturesQueryKey, normalizeAdminFeatures } from "@/features/admin/lib/admin-features";
import { queryErrorMessage } from "@/shared/api/client";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

import "./features-panel.css";

type FeatureKey =
    | "creditsEnabled"
    | "frontendModelsEnabled"
    | "pluginCenterEnabled"
    | "systemPluginsVisibleToUsers"
    | "localBridgeEnabled";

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

const bridgeFeatureRows: FeatureRow[] = [
    {
        key: "localBridgeEnabled",
        title: "本地连接 (mfn-bridge)",
        location: "顶栏 · 头像菜单 · 画布底栏",
        description: "允许用户绑定本机桌面客户端或 mfn CLI / MCP，并在信任范围内调度本地受控能力；关闭后隐藏全部入口并拒绝桥接调用。",
        icon: <Laptop className="size-4" aria-hidden="true" />,
    },
];

const allFeatureRows = [
    ...modelFeatureRows,
    ...pluginFeatureRows.flatMap((row) => [row, ...(row.children || [])]),
    ...bridgeFeatureRows,
];
const parentByKey = new Map(pluginFeatureRows.flatMap((row) => (row.children || []).map((child) => [child.key, row.key] as const)));



function sameFeatures(left: FeatureAvailability, right: FeatureAvailability) {
    return (
        left.creditsEnabled === right.creditsEnabled &&
        left.frontendModelsEnabled === right.frontendModelsEnabled &&
        left.pluginCenterEnabled === right.pluginCenterEnabled &&
        left.systemPluginsVisibleToUsers === right.systemPluginsVisibleToUsers &&
        left.localBridgeEnabled === right.localBridgeEnabled
    );
}

function StatusBadge({ label, tone = "neutral" }: { label: string; tone?: "neutral" | "success" | "warning" }) {
    return <span className={`afp-badge${tone === "neutral" ? "" : ` is-${tone}`}`}>{label}</span>;
}

export default function AdminFeaturesPage() {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const queryClient = useQueryClient();
    const queryKey = adminFeaturesQueryKey(token);
    const [saveError, setSaveError] = useState("");

    const query = useQuery({
        queryKey,
        queryFn: async ({ signal }) => normalizeAdminFeatures((await fetchAdminFeatureAvailability(signal)).features),
        enabled: Boolean(token),
    });

    const savedFeatures = query.data ?? null;
    const loading = query.isPending;
    const refreshing = query.isFetching && !query.isPending;
    const loadError = query.isError ? queryErrorMessage(query.error, "读取功能开放配置失败") : "";

    const saveMutation = useMutation({
        mutationFn: async ({ key, enabled, expected }: { key: FeatureKey; enabled: boolean; expected: FeatureAvailability }) => {
            const value = normalizeAdminFeatures((await saveAdminFeatureAvailability(expected)).features);
            if (!sameFeatures(value, expected)) {
                throw new Error("服务端返回的功能状态与本次保存内容不一致，请重新读取后核对");
            }
            return { key, enabled, value };
        },
        onSuccess: ({ key, enabled, value }) => {
            queryClient.setQueryData(queryKey, value);
            void useConfigStore.getState().loadPublicSettings();
            setSaveError("");
            const title = key === "frontendModelsEnabled" ? "模型来源" : allFeatureRows.find((row) => row.key === key)?.title || "功能";
            message.success(
                key === "frontendModelsEnabled"
                    ? `${title}已切换为${enabled ? "前台模型目录" : "系统渠道"}`
                    : `${title}已${enabled ? "开启" : "关闭"}，前台立即生效`,
            );
        },
        onError: (error) => {
            const errorMessage = error instanceof Error ? error.message : "保存功能开放配置失败";
            setSaveError(`${errorMessage}。已恢复修改前状态。`);
            message.error(errorMessage);
        },
    });

    const savingKey = saveMutation.isPending ? saveMutation.variables?.key ?? null : null;
    const saving = savingKey !== null;
    const draftFeatures = saveMutation.isPending && saveMutation.variables ? saveMutation.variables.expected : savedFeatures;

    const reload = async (announce = false) => {
        const result = await query.refetch();
        if (result.isSuccess) {
            setSaveError("");
            if (announce) message.success("已重新读取当前功能状态");
        } else if (result.isError) {
            message.error(result.error instanceof Error ? result.error.message : "读取功能开放配置失败");
        }
    };

    const setFeature = (key: FeatureKey, enabled: boolean) => {
        if (!token || !savedFeatures || saving || savedFeatures[key] === enabled) return;
        const expected = { ...savedFeatures, [key]: enabled };
        setSaveError("");
        saveMutation.mutate({ key, enabled, expected });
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
                    <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={() => void reload()}>
                        重新读取
                    </Button>
                </div>
            </div>
        );
    }

    const totalCount = 5;
    const openCount =
        Number(draftFeatures.creditsEnabled) +
        Number(draftFeatures.frontendModelsEnabled) +
        Number(draftFeatures.pluginCenterEnabled) +
        Number(draftFeatures.pluginCenterEnabled && draftFeatures.systemPluginsVisibleToUsers) +
        Number(draftFeatures.localBridgeEnabled);
    const modelOpen = Number(draftFeatures.creditsEnabled) + Number(draftFeatures.frontendModelsEnabled);
    const pluginOpen = Number(draftFeatures.pluginCenterEnabled) + Number(draftFeatures.pluginCenterEnabled && draftFeatures.systemPluginsVisibleToUsers);
    const bridgeOpen = Number(draftFeatures.localBridgeEnabled);

    return (
        <div className="afp" aria-label="功能开放控制台">
            <div className="afp-command-bar">
                <div className="afp-command-copy" aria-live="polite">
                    <strong>{saving ? "正在保存…" : "切换即保存，前台立即生效"}</strong>
                    <StatusBadge label={`${openCount} / ${totalCount} 已开放`} />
                </div>
                <Button icon={<RefreshCw className="size-4" />} loading={refreshing} disabled={saving} onClick={() => void reload(true)}>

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
                    <StatusBadge label={`${modelOpen} / 2 已开放`} tone={modelOpen === 2 ? "success" : "neutral"} />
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

            <section className="afp-group" aria-labelledby="afp-group-bridge">
                <header className="afp-group-header">
                    <span className="afp-group-icon">
                        <Laptop className="size-4" aria-hidden="true" />
                    </span>
                    <div className="afp-group-copy">
                        <h2 id="afp-group-bridge">本地连接与协同</h2>
                        <p>控制桌面客户端、mfn CLI / MCP 与画布 Agent 本地设备调度的总开关</p>
                    </div>
                    <StatusBadge label={`${bridgeOpen} / 1 已开放`} tone={bridgeOpen === 1 ? "success" : "neutral"} />
                </header>
                <div className="afp-list">
                    {bridgeFeatureRows.map((row) => (
                        <FeatureRowView key={row.key} row={row} draft={draftFeatures} savingKey={savingKey} onChange={requestFeatureChange} />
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
                            <Link to="/admin/plugins" className="afp-link">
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
                        {draft.frontendModelsEnabled ? (
                            <Link to="/admin/logical-models" className="afp-link">
                                配置前台模型
                                <ArrowUpRight className="size-3" aria-hidden="true" />
                            </Link>
                        ) : null}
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
