import { CloudUpload, Copy, RefreshCw, Search } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Card, Input, Select, Space, Switch, Table, Tag, Tooltip, Typography, Upload } from "antd";
import type { ColumnsType } from "antd/es/table";
import { Link } from "react-router";
import { useMemo, useState } from "react";

import {
    fetchAdminPlugins,
    setPluginPlatformAvailability,
    uninstallAdminPlugin,
    uploadAdminPlugin,
    type AdminPlugin,
    type AdminPluginState,
} from "@/shared/api/plugins";
import { useUserStore } from "@/shared/stores/use-user-store";

import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import { AdminPluginDetailDrawer } from "./admin-plugin-detail-drawer";

const kindOptions = [
    { value: "all", label: "全部类型" },
    { value: "application", label: "应用" },
    { value: "protocol", label: "协议" },
    { value: "payment", label: "支付" },
    { value: "sms", label: "短信" },
    { value: "uploaded", label: "仅上传包" },
];

function kindLabel(kind: string) {
    if (kind === "application") return "应用";
    if (kind === "protocol") return "协议";
    if (kind === "payment") return "支付";
    if (kind === "sms") return "短信";
    return kind || "-";
}

function originLabel(origin: string) {
    if (origin === "official") return "官方";
    if (origin === "system") return "系统";
    if (origin === "uploaded") return "上传";
    return origin || "-";
}

export default function AdminPluginsPage() {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const queryClient = useQueryClient();
    const [keyword, setKeyword] = useState("");
    const [kind, setKind] = useState("all");
    const [detailId, setDetailId] = useState("");

    const query = useQuery({
        queryKey: ["admin", "plugins", token],
        queryFn: ({ signal }) => fetchAdminPlugins(signal),
        enabled: Boolean(token),
    });

    const plugins = query.data?.plugins ?? [];
    const states = query.data?.states ?? {};

    const detailPlugin = useMemo(
        () => plugins.find((item) => item.manifest.id === detailId) ?? null,
        [detailId, plugins],
    );

    const filtered = useMemo(() => {
        const q = keyword.trim().toLowerCase();
        return plugins.filter((item) => {
            if (kind === "uploaded" && item.management.origin !== "uploaded") return false;
            if (kind !== "all" && kind !== "uploaded" && item.management.kind !== kind) return false;
            if (!q) return true;
            const hay = [item.manifest.name, item.manifest.id, item.manifest.description, item.manifest.author].filter(Boolean).join(" ").toLowerCase();
            return hay.includes(q);
        });
    }, [kind, keyword, plugins]);

    const reload = () => void queryClient.invalidateQueries({ queryKey: ["admin", "plugins"] });

    const availabilityMutation = useMutation({
        mutationFn: ({ id, available }: { id: string; name: string; available: boolean }) => setPluginPlatformAvailability(id, available),
        onSuccess: (_result, { available, name }) => {
            message.success(`${name}已${available ? "开放" : "停用"}`);
            reload();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "更新失败"),
    });
    const savingId = availabilityMutation.isPending ? (availabilityMutation.variables?.id ?? "") : "";

    const uninstallMutation = useMutation({
        mutationFn: (id: string) => uninstallAdminPlugin(id),
        onSuccess: () => {
            message.success("已卸载");
            reload();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "卸载失败"),
    });

    const uploadMutation = useMutation({
        mutationFn: (file: File) => uploadAdminPlugin(file),
        onSuccess: () => {
            message.success("插件已安装");
            reload();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "安装失败"),
    });
    const uploading = uploadMutation.isPending;

    const toggleAvailability = (item: AdminPlugin, available: boolean) => {
        availabilityMutation.mutate({ id: item.manifest.id, name: item.manifest.name, available });
    };

    const uninstall = (item: AdminPlugin) => {
        modal.confirm({
            title: `卸载「${item.manifest.name}」？`,
            content: "将删除插件包及平台状态，用户启用记录也会清除，不可撤销。",
            okText: "确认卸载",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: () => uninstallMutation.mutateAsync(item.manifest.id),
        });
    };

    const columns: ColumnsType<AdminPlugin> = [
        {
            title: "插件名称",
            key: "name",
            width: 220,
            ellipsis: true,
            render: (_, row) => {
                const paymentList = row.manifest.contributes?.paymentProviders;
                const paymentIcon = Array.isArray(paymentList) && paymentList[0] && typeof paymentList[0] === "object" && "icon" in paymentList[0]
                    ? String((paymentList[0] as { icon?: unknown }).icon || "")
                    : undefined;
                return (
                    <div className="flex min-w-0 items-center gap-2.5">
                        <AdminProtocolIcon
                            id={row.manifest.id}
                            name={row.manifest.name}
                            author={row.manifest.author}
                            kind={row.management.kind}
                            paymentIcon={paymentIcon}
                            size="sm"
                        />
                        <Button type="link" className="!h-auto min-w-0 flex-1 justify-start !p-0 font-medium" onClick={() => setDetailId(row.manifest.id)}>
                            <span className="truncate">{row.manifest.name}</span>
                        </Button>
                    </div>
                );
            },
        },
        {
            title: "插件 ID",
            key: "id",
            width: 220,
            render: (_, row) => {
                const id = row.manifest.id;
                return (
                    <div className="flex min-w-0 items-center gap-0.5">
                        <Typography.Text ellipsis={{ tooltip: id }} className="min-w-0 flex-1 font-mono text-xs">
                            {id}
                        </Typography.Text>
                        <Tooltip title="复制 ID">
                            <Button
                                type="text"
                                size="small"
                                className="!h-6 !w-6 shrink-0 !p-0"
                                icon={<Copy size={12} className="text-[var(--ant-color-text-secondary)]" />}
                                aria-label={`复制 ${id}`}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    void navigator.clipboard.writeText(id).then(
                                        () => message.success("已复制插件 ID"),
                                        () => message.error("复制失败"),
                                    );
                                }}
                            />
                        </Tooltip>
                    </div>
                );
            },
        },
        {
            title: "类型",
            width: 88,
            render: (_, row) => <Tag>{kindLabel(row.management.kind)}</Tag>,
        },
        {
            title: "来源",
            width: 88,
            render: (_, row) => originLabel(row.management.origin),
        },
        {
            title: "运行时",
            width: 100,
            render: (_, row) => {
                const color = row.status === "enabled" ? "success" : row.status === "invalid" ? "error" : "default";
                return (
                    <Space orientation="vertical" size={0}>
                        <Tag color={color}>{row.status}</Tag>
                        {row.error ? (
                            <Typography.Text type="danger" className="max-w-[200px] text-xs" ellipsis={{ tooltip: row.error }}>
                                {row.error}
                            </Typography.Text>
                        ) : null}
                    </Space>
                );
            },
        },
        {
            title: "平台开放",
            width: 100,
            render: (_, row) => {
                const state: AdminPluginState | undefined = states[row.manifest.id];
                const checked = state?.platformAvailable ?? row.status === "enabled";
                return (
                    <Switch
                        checked={checked}
                        loading={savingId === row.manifest.id}
                        onChange={(value) => void toggleAvailability(row, value)}
                    />
                );
            },
        },
        {
            title: "用户启用",
            width: 96,
            render: (_, row) => {
                const state = states[row.manifest.id];
                if (!state) return "-";
                return state.enabledUserCount > 0 ? `${state.enabledUserCount} 人` : "0";
            },
        },
        {
            title: "说明",
            ellipsis: true,
            render: (_, row) => {
                const text = row.error || row.manifest.description?.trim() || "";
                return (
                    <Typography.Text
                        type={row.error ? "danger" : "secondary"}
                        className="text-sm"
                        ellipsis={{ tooltip: text || "—" }}
                    >
                        {text || "—"}
                    </Typography.Text>
                );
            },
        },
        {
            title: "操作",
            width: 100,
            render: (_, row) => (
                <Space size={4}>
                    <Button size="small" onClick={() => setDetailId(row.manifest.id)}>
                        查看
                    </Button>
                    {row.management.origin === "uploaded" ? (
                        <Button type="link" danger size="small" onClick={() => uninstall(row)}>
                            卸载
                        </Button>
                    ) : null}
                </Space>
            ),
        },
    ];

    return (
        <main className="space-y-4 p-3 md:p-6">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <Typography.Title level={4} className="!mb-0">插件管理</Typography.Title>
                    <p className="mt-1 text-sm text-[var(--ant-color-text-secondary)]">
                        管理平台插件开放状态、上传自定义协议/支付包。                        声明式请求协议见
                        <Link to="/admin/request-protocols" className="mx-1">
                            请求协议
                        </Link>
                        列表。
                    </p>
                </div>
                <Space wrap>
                    <Tooltip title="刷新">
                        <Button icon={<RefreshCw size={14} />} onClick={reload} loading={query.isFetching} aria-label="刷新" />
                    </Tooltip>
                    <Upload
                        accept=".zip,.yingce-plugin"
                        showUploadList={false}
                        beforeUpload={(file) => {
                            uploadMutation.mutate(file as File);
                            return false;
                        }}
                    >
                        <Button type="primary" icon={<CloudUpload size={14} />} loading={uploading}>
                            上传插件包
                        </Button>
                    </Upload>
                </Space>
            </div>

            <Card variant="borderless">
                <Space wrap className="mb-3 w-full">
                    <Input.Search allowClear enterButton={<Search size={14} />} placeholder="搜索名称、ID、作者" style={{ width: 300 }} value={keyword} onChange={(e) => setKeyword(e.target.value)} />
                    <Select style={{ width: 160 }} options={kindOptions} value={kind} onChange={setKind} />
                    <Typography.Text type="secondary">共 {filtered.length} 项</Typography.Text>
                </Space>
                <Table<AdminPlugin> rowKey={(row) => row.manifest.id} loading={query.isLoading} columns={columns} dataSource={filtered} pagination={{ pageSize: 20, showSizeChanger: true }} scroll={{ x: 1180 }} />
            </Card>
            <AdminPluginDetailDrawer
                plugin={detailPlugin}
                state={detailPlugin ? states[detailPlugin.manifest.id] : undefined}
                onClose={() => setDetailId("")}
            />
        </main>
    );
}