import { useMutation } from "@tanstack/react-query";
import { Activity, Copy, Download, KeyRound, MoreHorizontal, Play, Trash2 } from "lucide-react";
import { App, Button, Dropdown, Space, Table, Tag, Tooltip } from "antd";
import type { MenuProps } from "antd";

import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import { probeAdminChannelKeys } from "@/features/admin/services/gateway-policy";
import { queryErrorMessage } from "@/shared/api/client";

import { ChannelEditorDrawer } from "./channel-editor-drawer";
import { resolveChannelInventory } from "./channel-inventory";
import { ChannelTestModal } from "./channel-test-modal";
import { matchVendorPresetForChannel } from "./channel-vendor-presets";
import type { ChannelSettingsState } from "./use-channel-settings";

function formatShortHost(raw?: string): string {
    const trimmed = String(raw || "").trim();
    if (!trimmed) return "未配置接口地址";
    try {
        const parsed = new URL(trimmed);
        return `${parsed.host}${parsed.pathname.replace(/\/+$/, "")}`;
    } catch {
        return trimmed;
    }
}

export function ChannelSettingsSection({ state }: { state: ChannelSettingsState }) {
    const { message, modal } = App.useApp();
    const {
        channels,
        inventoryByChannelId,
        isDeleting,
        isDuplicating,
        loadSettings,
        openChannelDrawer,
        openTestDialog,
        deleteChannel,
        duplicateChannel,
    } = state;

    const probeMutation = useMutation({
        mutationFn: probeAdminChannelKeys,
        onSuccess: (res) => {
            void loadSettings();
            message.success(`探活完成：${res.summary.healthyKeys}/${res.summary.totalKeys} 把 Key 可用`);
        },
        onError: (err) => message.error(queryErrorMessage(err, "渠道探活失败")),
    });

    const confirmDelete = (id: string, name: string) => {
        modal.confirm({
            title: `确认删除渠道「${name || "未命名渠道"}」？`,
            content: "将软删本渠道、清空全部加密密钥并仅下线本渠道下的模型，不会影响其他渠道。",
            okText: "确认删除",
            cancelText: "取消",
            okButtonProps: { danger: true, loading: isDeleting },
            onOk: () => deleteChannel(id).catch(() => undefined),
        });
    };

    return (
        <>
            <Table
                rowKey="id"
                pagination={false}
                scroll={{ x: 880 }}
                dataSource={channels.map((channel, index) => ({ ...channel, _index: index }))}
                columns={[
                    {
                        title: "渠道",
                        dataIndex: "name",
                        render: (value, item) => {
                            const vendor = matchVendorPresetForChannel(item.baseUrl, item.name);
                            return (
                                <div className="flex min-w-0 items-center gap-2.5">
                                    <AdminProtocolIcon id={vendor.id} name={value || vendor.name} size="sm" />
                                    <div className="min-w-0">
                                        <div className="flex items-center gap-1.5">
                                            <span className="truncate font-medium">{value || "未命名渠道"}</span>
                                            {item.bridgeId ? <Tag className="!m-0 text-[10.5px]">Bridge</Tag> : null}
                                        </div>
                                        <div
                                            className="max-w-[320px] truncate font-mono text-[11px] text-[var(--ant-color-text-tertiary)]"
                                            title={item.baseUrl}
                                        >
                                            {formatShortHost(item.baseUrl)}
                                        </div>
                                    </div>
                                </div>
                            );
                        },
                    },
                    {
                        title: "密钥池",
                        key: "pool",
                        width: 220,
                        render: (_, item) => {
                            const pool = item.keyPool;
                            const hasKeys = Boolean(pool && pool.totalKeys > 0);

                            const warningParts: string[] = [];
                            if (pool?.coolingKeys) warningParts.push(`${pool.coolingKeys} 熔断`);
                            if (pool?.autoDisabledKeys) warningParts.push(`${pool.autoDisabledKeys} 自动停用`);

                            return (
                                <div className="flex items-center justify-between gap-2">
                                    <button
                                        type="button"
                                        onClick={() => openChannelDrawer(item._index, "keys")}
                                        className="min-w-0 cursor-pointer border-0 bg-transparent p-0 text-left transition-opacity hover:opacity-80"
                                    >
                                        <div className="flex items-center gap-1.5 text-xs tabular-nums">
                                            {hasKeys && pool ? (
                                                <span
                                                    className={`font-medium ${
                                                        pool.healthyKeys === 0
                                                            ? "text-[var(--ant-color-error)]"
                                                            : "text-[var(--ant-color-text)]"
                                                    }`}
                                                >
                                                    {pool.healthyKeys}/{pool.totalKeys} Key
                                                </span>
                                            ) : item.hasApiKey ? (
                                                <span className="font-medium text-[var(--ant-color-text)]">已配密钥</span>
                                            ) : (
                                                <span className="text-[var(--ant-color-warning)]">未配密钥</span>
                                            )}
                                        </div>
                                        <div className="mt-0.5 text-[11px]">
                                            {warningParts.length > 0 ? (
                                                <span className="text-[var(--ant-color-warning)]">{warningParts.join(" · ")}</span>
                                            ) : hasKeys ? (
                                                <span className="text-[var(--ant-color-text-tertiary)]">
                                                    {item.keySelectionMode === "random" ? "随机均衡" : "顺序轮询"} · 点击管理
                                                </span>
                                            ) : (
                                                <span className="text-[var(--ant-color-text-tertiary)]">点击配置密钥池</span>
                                            )}
                                        </div>
                                    </button>
                                    {hasKeys ? (
                                        <Tooltip title="探活该渠道全部密钥">
                                            <Button
                                                type="text"
                                                size="small"
                                                icon={<Activity size={13} />}
                                                loading={probeMutation.isPending && probeMutation.variables === item.id}
                                                onClick={() => probeMutation.mutate(item.id)}
                                                aria-label={`探活渠道 ${item.name}`}
                                            />
                                        </Tooltip>
                                    ) : null}
                                </div>
                            );
                        },
                    },
                    {
                        title: "模型库存",
                        key: "models",
                        width: 210,
                        render: (_value: string[], item) => {
                            const inventory = resolveChannelInventory(inventoryByChannelId, item);
                            return (
                                <button
                                    type="button"
                                    onClick={() => openChannelDrawer(item._index, "models")}
                                    className="cursor-pointer border-0 bg-transparent p-0 text-left transition-opacity hover:opacity-80"
                                >
                                    {inventory.total > 0 ? (
                                        <>
                                            <div className="text-xs font-medium tabular-nums text-[var(--ant-color-text)]">
                                                {inventory.total} 库存{" "}
                                                <span className="font-normal text-[var(--ant-color-text-tertiary)]">
                                                    · {inventory.enabled} 启用
                                                </span>
                                            </div>
                                            <div className="mt-0.5 text-[11px] text-[var(--ant-color-text-tertiary)]">
                                                点击拉取或增补模型
                                            </div>
                                        </>
                                    ) : (
                                        <>
                                            <div className="text-xs text-[var(--ant-color-text-tertiary)]">尚无库存</div>
                                            <div className="mt-0.5 text-[11px] text-[var(--ant-color-primary)]">点击拉取 /models</div>
                                        </>
                                    )}
                                </button>
                            );
                        },
                    },
                    {
                        title: "状态",
                        dataIndex: "enabled",
                        width: 96,
                        render: (value) => (
                            <span
                                className={`inline-flex items-center gap-1.5 text-xs ${
                                    value ? "text-[var(--ant-color-success)]" : "text-[var(--ant-color-text-tertiary)]"
                                }`}
                            >
                                <span
                                    className="h-1.5 w-1.5 rounded-full"
                                    style={{
                                        background: value ? "var(--ant-color-success)" : "var(--ant-color-text-quaternary)",
                                    }}
                                />
                                {value ? "已启用" : "已停用"}
                            </span>
                        ),
                    },
                    {
                        title: "操作",
                        key: "actions",
                        width: 196,
                        align: "right",
                        render: (_, item) => {
                            const menuItems: MenuProps["items"] = [
                                {
                                    key: "keys",
                                    label: "管理密钥池",
                                    icon: <KeyRound size={13} />,
                                    onClick: () => openChannelDrawer(item._index, "keys"),
                                },
                                {
                                    key: "test",
                                    label: "测试模型",
                                    icon: <Play size={13} />,
                                    onClick: () => openTestDialog(item._index),
                                },
                                {
                                    key: "duplicate",
                                    label: "克隆渠道（不含密钥）",
                                    icon: <Copy size={13} />,
                                    disabled: isDuplicating,
                                    onClick: () => void duplicateChannel(item.id).catch(() => undefined),
                                },
                                { type: "divider" },
                                {
                                    key: "delete",
                                    label: "删除渠道",
                                    icon: <Trash2 size={13} />,
                                    danger: true,
                                    onClick: () => confirmDelete(item.id, item.name),
                                },
                            ];
                            return (
                                <Space size={4}>
                                    <Button size="small" icon={<Download size={13} />} onClick={() => openChannelDrawer(item._index, "models")}>
                                        导入模型
                                    </Button>
                                    <Button size="small" onClick={() => openChannelDrawer(item._index, "basic")}>
                                        编辑
                                    </Button>
                                    <Dropdown menu={{ items: menuItems }} trigger={["click"]} placement="bottomRight">
                                        <Button size="small" type="text" icon={<MoreHorizontal size={15} />} aria-label={`更多操作 ${item.name}`} />
                                    </Dropdown>
                                </Space>
                            );
                        },
                    },
                ]}
            />
            <ChannelEditorDrawer state={state} />
            <ChannelTestModal state={state} />
        </>
    );
}
