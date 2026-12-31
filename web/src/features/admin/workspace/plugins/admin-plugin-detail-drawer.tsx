import { Descriptions, Drawer, Empty, Table, Tabs, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { PluginMarkdown } from "@/shared/components/markdown/plugin-markdown";
import {
    getPluginDocumentation,
    listPluginConfigFields,
    pluginPermissionLabel,
    type PluginConfigFieldRow,
} from "@/features/admin/lib/plugin-documentation";
import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import type { AdminPlugin, AdminPluginState } from "@/shared/api/plugins";

import "./admin-plugin-detail-drawer.css";

function originLabel(origin: string) {
    if (origin === "official") return "官方";
    if (origin === "system") return "系统";
    if (origin === "uploaded") return "上传";
    return origin || "-";
}

function kindLabel(kind: string) {
    if (kind === "application") return "应用";
    if (kind === "protocol") return "协议";
    if (kind === "payment") return "支付";
    if (kind === "sms") return "短信";
    return kind || "-";
}

function activationLabel(scope: string) {
    return scope === "user" ? "用户自主启用" : "全局生效（管理员统一控制）";
}

function configurationLabel(scope?: string) {
    if (scope === "user") return "用户配置";
    if (scope === "system") return "系统配置";
    return "无需配置";
}

function runtimeLabel(manifest: AdminPlugin["manifest"]) {
    const names: Record<string, string> = {
        declarative: "声明式",
        sandbox: "沙箱",
        worker: "Worker",
        rpc: "RPC",
        wasm: "WASM",
        "trusted-backend": "受信后端",
    };
    const parts: string[] = [];
    const backend = manifest.runtime?.backend?.trim();
    const web = manifest.runtime?.web?.trim();
    if (backend) parts.push(`后端：${names[backend] || backend}`);
    if (web) parts.push(`前端：${names[web] || web}`);
    if (manifest.runtime?.backendEntry?.trim()) {
        parts.push(`入口：${manifest.runtime.backendEntry}`);
    }
    return parts.length ? parts.join(" · ") : "未声明";
}

type ContribRow = { category: string; items: string };

function labelList(items?: unknown[]): string {
    if (!items?.length) return "";
    return items
        .map((item) => {
            if (!item || typeof item !== "object") return "";
            const row = item as { id?: string; label?: string; providerId?: string };
            return (row.label || row.id || row.providerId || "").trim();
        })
        .filter(Boolean)
        .join("、");
}

function contributionRows(manifest: AdminPlugin["manifest"]): ContribRow[] {
    const c = manifest.contributes;
    if (!c) return [];
    const rows: ContribRow[] = [
        { category: "模型接入", items: labelList(c.providers) },
        { category: "支付", items: labelList(c.paymentProviders) },
        { category: "工作流", items: labelList(c.workflows) },
        { category: "短信", items: labelList(c.smsProviders) },
    ];
    return rows.filter((row) => row.items);
}

type Props = {
    plugin: AdminPlugin | null;
    state?: AdminPluginState;
    onClose: () => void;
};

const TAB_PANEL_BOTTOM_GAP = 20;

function TabScrollPanel({
    tabKey,
    activeTab,
    layoutKey,
    children,
}: {
    tabKey: string;
    activeTab: string;
    layoutKey: string;
    children: ReactNode;
}) {
    const ref = useRef<HTMLDivElement>(null);
    const [maxHeight, setMaxHeight] = useState<number>();

    const measure = useCallback(() => {
        const el = ref.current;
        if (!el || tabKey !== activeTab) return;
        const top = el.getBoundingClientRect().top;
        setMaxHeight(Math.max(160, window.innerHeight - top - TAB_PANEL_BOTTOM_GAP));
    }, [activeTab, tabKey]);

    useLayoutEffect(() => {
        if (tabKey !== activeTab) return;
        measure();
        window.addEventListener("resize", measure);
        let innerRaf = 0;
        const outerRaf = requestAnimationFrame(() => {
            measure();
            innerRaf = requestAnimationFrame(measure);
        });
        return () => {
            window.removeEventListener("resize", measure);
            cancelAnimationFrame(outerRaf);
            cancelAnimationFrame(innerRaf);
        };
    }, [activeTab, layoutKey, measure, tabKey]);

    return (
        <div
            ref={ref}
            className="admin-plugin-detail-tab-panel"
            style={maxHeight ? { maxHeight, overflowY: "auto" } : undefined}
        >
            {children}
        </div>
    );
}

export function AdminPluginDetailDrawer({ plugin, state, onClose }: Props) {
    const [activeTab, setActiveTab] = useState("basic");

    const pluginId = plugin?.manifest.id ?? "";

    useEffect(() => {
        setActiveTab("basic");
    }, [pluginId]);

    const contributionTable = useMemo(() => {
        if (!plugin) return [];
        return contributionRows(plugin.manifest);
    }, [plugin]);

    const configFields = useMemo(
        () => (plugin ? listPluginConfigFields(plugin.manifest) : []),
        [plugin],
    );

    const docText = useMemo(
        () => (plugin ? getPluginDocumentation(plugin.manifest, { omitConfigFields: true }) : ""),
        [plugin],
    );

    const drawerWidth = "62%";

    if (!plugin) {
        return <Drawer title="插件详情" open={false} onClose={onClose} size={drawerWidth} destroyOnHidden />;
    }

    const { manifest, management } = plugin;
    const platformAvailable = state?.platformAvailable ?? plugin.status === "enabled";
    const statusColor = plugin.status === "enabled" ? "success" : plugin.status === "invalid" ? "error" : "default";
    const descriptionText = manifest.description?.trim() || "—";
    const installedAt = formatTime(plugin.installedAt);
    const updatedAt = formatTime(plugin.updatedAt);
    const packageLabel =
        plugin.fileName || (management.origin === "uploaded" ? "—" : "随平台内置");

    const contribColumns: ColumnsType<ContribRow> = [
        { title: "能力", dataIndex: "category", width: 96 },
        { title: "贡献项", dataIndex: "items", ellipsis: true },
    ];

    const permissionTags = manifest.permissions?.length ? manifest.permissions : [];

    const configColumns: ColumnsType<PluginConfigFieldRow> = [
        {
            title: "字段",
            dataIndex: "name",
            width: 148,
            render: (name: string) => <Typography.Text className="font-mono text-xs">{name}</Typography.Text>,
        },
        { title: "类型", dataIndex: "type", width: 88 },
        {
            title: "必填",
            dataIndex: "required",
            width: 64,
            render: (value: boolean) => (value ? "是" : "否"),
        },
        {
            title: "含义",
            key: "meaning",
            render: (_, row) => row.label || row.description || "—",
        },
        {
            title: "默认值",
            dataIndex: "defaultValue",
            width: 120,
            ellipsis: true,
            render: (value?: string) => value || "—",
        },
    ];

    const tabPanel = (tabKey: string, content: ReactNode) => (
        <TabScrollPanel tabKey={tabKey} activeTab={activeTab} layoutKey={pluginId}>
            {content}
        </TabScrollPanel>
    );

    const tabItems = [
        {
            key: "basic",
            label: "基础信息",
            children: tabPanel(
                "basic",
                <>
                    {plugin.error ? (
                        <Typography.Paragraph type="danger" className="mb-3">
                            {plugin.error}
                        </Typography.Paragraph>
                    ) : null}
                    <Descriptions size="small" column={2} bordered>
                        <Descriptions.Item label="插件 ID" span={2}>
                            <Typography.Text copyable className="font-mono text-xs">
                                {manifest.id}
                            </Typography.Text>
                        </Descriptions.Item>
                        <Descriptions.Item label="版本">v{manifest.version}</Descriptions.Item>
                        <Descriptions.Item label="平台状态">
                            <Tag color={platformAvailable ? "success" : "default"}>{platformAvailable ? "已开放" : "已停用"}</Tag>
                        </Descriptions.Item>
                        <Descriptions.Item label="运行时状态">
                            <Tag color={statusColor}>{plugin.status}</Tag>
                        </Descriptions.Item>
                        <Descriptions.Item label="类型">{kindLabel(management.kind)}</Descriptions.Item>
                        <Descriptions.Item label="来源">{originLabel(management.origin)}</Descriptions.Item>
                        <Descriptions.Item label="来源验证">
                            {manifest.trusted === false ? <Tag color="warning">未验证</Tag> : <Tag color="success">已验证</Tag>}
                        </Descriptions.Item>
                        <Descriptions.Item label="作用范围">{activationLabel(management.activationScope)}</Descriptions.Item>
                        <Descriptions.Item label="配置方式">{configurationLabel(management.configurationScope)}</Descriptions.Item>
                        {state ? (
                            <Descriptions.Item label="已启用用户">{state.enabledUserCount} 人</Descriptions.Item>
                        ) : null}
                        {manifest.author ? <Descriptions.Item label="作者 / 厂商">{manifest.author}</Descriptions.Item> : null}
                        <Descriptions.Item label="数据来源">{plugin.source || "—"}</Descriptions.Item>
                        <Descriptions.Item label="安装包">{packageLabel}</Descriptions.Item>
                        {plugin.package ? <Descriptions.Item label="包标识">{plugin.package}</Descriptions.Item> : null}
                        {plugin.sha256 ? (
                            <Descriptions.Item label="SHA-256" span={2}>
                                <Typography.Text copyable className="break-all font-mono text-xs">
                                    {plugin.sha256}
                                </Typography.Text>
                            </Descriptions.Item>
                        ) : null}
                        {installedAt ? <Descriptions.Item label="安装时间">{installedAt}</Descriptions.Item> : null}
                        {updatedAt ? <Descriptions.Item label="更新时间">{updatedAt}</Descriptions.Item> : null}
                        {descriptionText !== "—" ? (
                            <Descriptions.Item label="说明" span={2}>
                                <Typography.Text type="secondary">{descriptionText}</Typography.Text>
                            </Descriptions.Item>
                        ) : null}
                    </Descriptions>
                </>,
            ),
        },
        {
            key: "config",
            label: "字段配置",
            children: tabPanel(
                "config",
                configFields.length ? (
                    <Table<PluginConfigFieldRow>
                        size="small"
                        rowKey="name"
                        pagination={false}
                        columns={configColumns}
                        dataSource={configFields}
                        scroll={{ x: 640 }}
                    />
                ) : (
                    <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="该插件未声明管理员 / 用户配置字段" />
                ),
            ),
        },
        {
            key: "capabilities",
            label: "能力与权限",
            children: tabPanel(
                "capabilities",
                <div className="space-y-4">
                    <Descriptions size="small" column={1} bordered title="运行方式">
                        <Descriptions.Item label="运行时">{runtimeLabel(manifest)}</Descriptions.Item>
                        {manifest.apiVersion ? (
                            <Descriptions.Item label="清单版本">{manifest.apiVersion}</Descriptions.Item>
                        ) : null}
                    </Descriptions>
                    {contributionTable.length > 0 ? (
                        <Table<ContribRow>
                            size="small"
                            rowKey="category"
                            pagination={false}
                            columns={contribColumns}
                            dataSource={contributionTable}
                        />
                    ) : (
                        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="未声明模型 / 支付 / 工作流等贡献" />
                    )}
                    <div>
                        <Typography.Title level={5} className="!mb-2 !text-sm">
                            权限
                        </Typography.Title>
                        {permissionTags.length ? (
                            <div className="flex flex-wrap gap-1">
                                {permissionTags.map((perm) => (
                                    <Tag key={perm} title={perm}>
                                        {pluginPermissionLabel(perm)}
                                    </Tag>
                                ))}
                            </div>
                        ) : (
                            <Typography.Text type="secondary">未声明权限</Typography.Text>
                        )}
                    </div>
                </div>,
            ),
        },
        {
            key: "docs",
            label: "文档",
            children: tabPanel("docs", <PluginMarkdown className="plugin-details-document" source={docText} />),
        },
    ];

    return (
        <Drawer
            rootClassName="admin-plugin-detail-drawer"
            title={
                <div className="flex min-w-0 items-center gap-2.5">
                    <AdminProtocolIcon
                        id={manifest.id}
                        name={manifest.name}
                        author={manifest.author}
                        kind={management.kind}
                        paymentIcon={
                            Array.isArray(manifest.contributes?.paymentProviders) &&
                            manifest.contributes.paymentProviders[0] &&
                            typeof manifest.contributes.paymentProviders[0] === "object" &&
                            "icon" in manifest.contributes.paymentProviders[0]
                                ? String((manifest.contributes.paymentProviders[0] as { icon?: unknown }).icon || "")
                                : undefined
                        }
                        size="md"
                    />
                    <span className="truncate">{manifest.name}</span>
                </div>
            }
            open
            onClose={() => {
                setActiveTab("basic");
                onClose();
            }}
            size={drawerWidth}
            destroyOnHidden
        >
            <Tabs activeKey={activeTab} onChange={setActiveTab} items={tabItems} animated={false} />
        </Drawer>
    );
}

function formatTime(value?: string) {
    if (!value) return "";
    const parsed = dayjs(value);
    return parsed.isValid() && parsed.year() > 1 ? parsed.format("YYYY-MM-DD HH:mm") : "";
}