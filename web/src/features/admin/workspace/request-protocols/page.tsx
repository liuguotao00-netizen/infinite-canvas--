import { Copy, History, Plus, RefreshCw, Search } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { App, Button, Card, Input, Modal, Space, Table, Tabs, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { Link } from "react-router";
import { useEffect, useMemo, useState } from "react";

import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import { formatAdminCapabilityLabel } from "@/features/admin/lib/capability-labels";
import { ProtocolEditor } from "@/features/admin/workspace/request-protocols/protocol-editor";
import { shortReleaseDigest } from "@/features/admin/workspace/request-protocols/protocol-form";
import { listAdminRequestProtocols, type RequestProtocol, type RequestProtocolRelease } from "@/features/admin/services/api/request-protocols";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

import "./protocols.css";

type ProtocolScopeTab = "official" | "relay" | "custom";



function capabilityLabel(item: RequestProtocol) {
    const cap = item.manifest.contributes?.providers?.[0]?.capabilities?.[0];
    if (!cap) return "—";
    return formatAdminCapabilityLabel(cap, cap);
}

export default function AdminRequestProtocolsPage() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const [scope, setScope] = useState<ProtocolScopeTab>("official");
    const [keyword, setKeyword] = useState("");
    const [editor, setEditor] = useState<{ item?: RequestProtocol; baseRelease?: RequestProtocolRelease; copy?: boolean }>();
    const [history, setHistory] = useState<RequestProtocol>();

    const query = useQuery({
        queryKey: ["admin", "request-protocols", token],
        queryFn: ({ signal }) => listAdminRequestProtocols(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取请求协议失败");
        if (text) message.error(text);
    }, [message, query.error]);

    const customCount = useMemo(() => (query.data ?? []).filter((item) => !item.readOnly).length, [query.data]);

    const counts = useMemo(() => {
        const list = query.data ?? [];
        let official = 0;
        let relay = 0;
        let custom = 0;
        for (const item of list) {
            if (!item.readOnly) custom += 1;
            else if (item.upstreamKind === "official") official += 1;
            else relay += 1;
        }
        return { official, relay, custom };
    }, [query.data]);

    const scopeOptions = useMemo(
        () => [
            { key: "official", label: `官方内置 (${counts.official})` },
            { key: "relay", label: `聚合中转 (${counts.relay})` },
            { key: "custom", label: `自定义协议 (${counts.custom})` },
        ],
        [counts],
    );

    const rows = useMemo(() => {
        const q = keyword.trim().toLowerCase();
        return (query.data ?? []).filter((item) => {
            if (scope === "custom" && item.readOnly) return false;
            if (scope === "official" && (!item.readOnly || item.upstreamKind !== "official")) return false;
            if (scope === "relay" && (!item.readOnly || item.upstreamKind === "official")) return false;
            if (!q) return true;
            const provider = item.manifest.contributes?.providers?.[0];
            const hay = [item.id, item.providerId, item.manifest.name, provider?.create?.path, provider?.poll?.path].filter(Boolean).join(" ").toLowerCase();
            return hay.includes(q);
        });
    }, [keyword, query.data, scope]);

    const columns: ColumnsType<RequestProtocol> = [
        {
            title: "协议",
            key: "name",
            render: (_, row) => (
                <div className="flex min-w-0 items-center gap-2.5">
                    <AdminProtocolIcon id={row.providerId || row.id} name={row.manifest.name} author={row.manifest.author} size="sm" />
                    <div className="min-w-0">
                        <button type="button" className="protocol-name text-left" onClick={() => setEditor({ item: row })}>
                            {row.manifest.name}
                        </button>
                        <Typography.Text type="secondary" className="text-xs font-mono">
                            {row.providerId}
                            {row.providerId !== row.id ? ` · ${row.id}` : ""}
                        </Typography.Text>
                    </div>
                </div>
            ),
        },
        {
            title: "能力",
            width: 80,
            render: (_, row) => capabilityLabel(row),
        },
        {
            title: "接口",
            width: 280,
            render: (_, row) => {
                const p = row.manifest.contributes?.providers?.[0];
                if (!p?.create) return "—";
                return (
                    <div className="protocol-endpoints text-xs leading-5">
                        <span>
                            {p.create.method} {p.create.path}
                        </span>
                        <span>{p.poll?.path ? `${p.poll.method} ${p.poll.path}` : "同步返回"}</span>
                    </div>
                );
            },
        },
        {
            title: "发行版",
            width: 130,
            render: (_, row) => (
                <Space orientation="vertical" size={0}>
                    <span>v{row.version}</span>
                    <Typography.Text type="secondary" className="text-xs">
                        {row.releases.length > 1 ? `${row.releases.length} 个归档` : shortReleaseDigest(row.sha256) || "当前"}
                    </Typography.Text>
                </Space>
            ),
        },
        {
            title: "状态",
            width: 100,
            render: (_, row) => (
                <Space wrap size={4}>
                    <Tag color={row.enabled ? "success" : "default"}>{row.enabled ? "启用" : "停用"}</Tag>
                    {row.readOnly ? <Tag>内置</Tag> : <Tag color="blue">可编辑</Tag>}
                </Space>
            ),
        },
        {
            title: "模型绑定",
            width: 88,
            render: (_, row) => `${row.bindings?.length ?? 0} 处`,
        },
        {
            title: "操作",
            width: 220,
            render: (_, row) => (
                <Space wrap size={0}>
                    <Button size="small" type="link" onClick={() => setEditor({ item: row })}>
                        {row.readOnly ? "查看" : "编辑"}
                    </Button>
                    <Button size="small" type="link" icon={<Copy size={14} />} onClick={() => setEditor({ item: row, copy: true })}>
                        复制
                    </Button>
                    {row.releases.length > 0 && (
                        <Button size="small" type="link" icon={<History size={14} />} onClick={() => setHistory(row)}>
                            版本
                        </Button>
                    )}
                </Space>
            ),
        },
    ];

    return (
        <main className="request-protocol-page space-y-4 p-3 md:p-6">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <Typography.Title level={4} className="!mb-0">请求协议</Typography.Title>
                    <p className="mt-1 text-sm text-[var(--ant-color-text-secondary)]">
                        在线配置声明式协议、离线校验后发布为 .yingce-plugin 发行版。渠道模型绑定后续与影策 batch 能力对齐；安装包亦可在
                        <Link to="/admin/plugins" className="mx-1">
                            插件管理
                        </Link>
                        上传。
                    </p>
                </div>
                <Space wrap>
                    <Tooltip title="刷新">
                        <Button icon={<RefreshCw size={14} />} onClick={() => void query.refetch({ cancelRefetch: false })} loading={query.isFetching} aria-label="刷新" />
                    </Tooltip>
                    <Button type="primary" icon={<Plus size={14} />} onClick={() => setEditor({})}>
                        新建协议
                    </Button>
                </Space>
            </div>

            <div className="protocol-page-summary">
                <div>
                    <strong>{customCount}</strong>
                    <span>自定义协议</span>
                </div>
                <div>
                    <strong>{(query.data ?? []).filter((item) => !item.readOnly).reduce((sum, item) => sum + item.releases.length, 0)}</strong>
                    <span>归档发行版</span>
                </div>
                <p>先校验映射，再发布；旧版本保留，在途任务沿用原摘要。</p>
            </div>

            <Card variant="borderless">
                <Tabs activeKey={scope} onChange={(key) => setScope((key === "official" || key === "relay" || key === "custom" ? key : "official"))} items={scopeOptions} className="mb-2" />
                <Space wrap className="mb-3 w-full">
                    <Input.Search allowClear enterButton={<Search size={14} />} placeholder="搜索 ID、名称、路径" style={{ width: 300 }} value={keyword} onChange={(e) => setKeyword(e.target.value)} />
                    <Typography.Text type="secondary">共 {rows.length} 项</Typography.Text>
                </Space>
                <Table<RequestProtocol> rowKey={(row) => `${row.id}:${row.providerId}`} loading={query.isLoading} columns={columns} dataSource={rows} pagination={{ pageSize: 20, showSizeChanger: true }} scroll={{ x: 1080 }} />
            </Card>

            {editor && (
                <ProtocolEditor
                    key={`${editor.item?.id || "new"}:${editor.baseRelease?.sha256 || editor.item?.sha256 || ""}:${Boolean(editor.copy)}`}
                    item={editor.item}
                    baseRelease={editor.baseRelease}
                    copy={editor.copy}
                    onClose={() => setEditor(undefined)}
                    onSaved={async () => {
                        await query.refetch({ cancelRefetch: false });
                        setScope("custom");
                    }}
                />
            )}

            <Modal
                open={Boolean(history)}
                title={history ? `发行版本 · ${history.manifest.name}` : "发行版本"}
                footer={<Button onClick={() => setHistory(undefined)}>关闭</Button>}
                onCancel={() => setHistory(undefined)}
                width={720}
            >
                <p className="protocol-hint">可多版本归档；基于旧版编辑将递增新版本号。</p>
                {history?.releases.map((release) => (
                    <div className="protocol-version-row" key={release.sha256 || release.version}>
                        <div>
                            <strong>v{release.version}</strong>
                            <Tag color={release.current ? "success" : "default"}>{release.current ? "当前" : "归档"}</Tag>
                            {release.sha256 ? (
                                <Typography.Text code className="text-xs">
                                    {shortReleaseDigest(release.sha256)}
                                </Typography.Text>
                            ) : null}
                            <Typography.Text type="secondary" className="text-xs">
                                {release.bindings.length} 个绑定
                            </Typography.Text>
                        </div>
                        <Button
                            size="small"
                            onClick={() => {
                                const target = history;
                                setHistory(undefined);
                                setEditor({ item: target, baseRelease: release });
                            }}
                        >
                            {history.readOnly ? "查看" : "基于此版编辑"}
                        </Button>
                    </div>
                ))}
            </Modal>
        </main>
    );
}