"use client";

import { App, Card, Col, Input, Row, Space, Switch, Tag, Typography } from "antd";
import { PlugZap, RefreshCw, Search } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";

import {
    fetchUserPlugins,
    setUserPluginEnabled,
    type UserBackendPlugin,
    type UserPluginState,
} from "@/services/api/user-plugins";
import { useUserStore } from "@/stores/use-user-store";

export default function UserPluginsPage() {
    const token = useUserStore((s) => s.token);
    const { message } = App.useApp();
    const [loading, setLoading] = useState(true);
    const [plugins, setPlugins] = useState<UserBackendPlugin[]>([]);
    const [states, setStates] = useState<Record<string, UserPluginState>>({});
    const [search, setSearch] = useState("");
    const [toggling, setToggling] = useState<string | null>(null);

    const load = useCallback(async () => {
        if (!token) return;
        setLoading(true);
        try {
            const data = await fetchUserPlugins(token);
            setPlugins(data.plugins || []);
            setStates(data.states || {});
        } catch (error) {
            message.error(error instanceof Error ? error.message : "加载插件中心失败");
        } finally {
            setLoading(false);
        }
    }, [token, message]);

    useEffect(() => {
        void load();
    }, [load]);

    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase();
        if (!q) return plugins;
        return plugins.filter((p) => {
            const m = p.manifest;
            return m.id.toLowerCase().includes(q) || m.name.toLowerCase().includes(q) || (m.description || "").toLowerCase().includes(q);
        });
    }, [plugins, search]);

    const onToggle = async (plugin: UserBackendPlugin, enabled: boolean) => {
        if (!token) return;
        const state = states[plugin.manifest.id];
        if (state && !state.canToggle) {
            message.warning(state.blockedReason || "当前无法切换此插件");
            return;
        }
        setToggling(plugin.manifest.id);
        try {
            const next = await setUserPluginEnabled(plugin.manifest.id, enabled, token);
            setStates((prev) => ({ ...prev, [plugin.manifest.id]: next }));
            message.success(enabled ? "已启用" : "已关闭");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            setToggling(null);
        }
    };

    return (
        <main className="mx-auto max-w-6xl p-4 md:p-8">
            <div className="mb-6 flex flex-wrap items-start justify-between gap-4">
                <div>
                    <Typography.Title level={3} style={{ margin: 0, display: "flex", alignItems: "center", gap: 8 }}>
                        <PlugZap className="size-7" />
                        插件中心
                    </Typography.Title>
                    <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 8 }}>
                        启用平台已开放的插件；配置与画布节点扩展将随后端运行时逐步接入。
                    </Typography.Paragraph>
                </div>
                <Space>
                    <Input
                        allowClear
                        prefix={<Search className="size-4 text-stone-400" />}
                        placeholder="搜索插件"
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        style={{ width: 220 }}
                    />
                    <button
                        type="button"
                        className="inline-flex items-center gap-1 rounded-md border border-stone-200 px-3 py-1.5 text-sm dark:border-stone-700"
                        onClick={() => void load()}
                        disabled={loading}
                    >
                        <RefreshCw className={`size-4 ${loading ? "animate-spin" : ""}`} />
                        刷新
                    </button>
                </Space>
            </div>

            <Row gutter={[16, 16]}>
                {filtered.map((plugin) => {
                    const m = plugin.manifest;
                    const state = states[m.id];
                    const enabled = state?.effectiveEnabled ?? false;
                    const kind = plugin.management?.kind || "application";
                    return (
                        <Col key={m.id} xs={24} md={12} lg={8}>
                            <Card loading={loading} title={m.name} extra={<Tag>{kind}</Tag>}>
                                <Typography.Paragraph type="secondary" ellipsis={{ rows: 2, expandable: true }}>
                                    {m.description || m.documentation?.slice(0, 120) || "无描述"}
                                </Typography.Paragraph>
                                <Typography.Text code style={{ fontSize: 12 }}>
                                    {m.id} · v{m.version}
                                </Typography.Text>
                                <div className="mt-4 flex items-center justify-between">
                                    <Space size={4}>
                                        <Tag color={plugin.status === "enabled" ? "success" : "default"}>{plugin.status}</Tag>
                                        {state?.blockedReason ? <Tag color="warning">受限</Tag> : null}
                                    </Space>
                                    <Switch
                                        checked={enabled}
                                        loading={toggling === m.id}
                                        disabled={!state?.canToggle && !enabled}
                                        onChange={(checked) => void onToggle(plugin, checked)}
                                    />
                                </div>
                            </Card>
                        </Col>
                    );
                })}
            </Row>
            {!loading && filtered.length === 0 ? (
                <Typography.Text type="secondary">暂无可用插件或未匹配搜索条件。</Typography.Text>
            ) : null}
        </main>
    );
}